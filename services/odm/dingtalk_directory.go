// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"strings"

	audit_model "gitea.dev/models/audit"
	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/services/audit"

	"xorm.io/builder"
)

type DingTalkPerson struct {
	*odm_model.OrganizationEmployee `xorm:"extends"`
	PLMUsername string                  `json:"plm_username"`
	Departments []*odm_model.Department `json:"departments,omitempty" xorm:"-"`
}

type DingTalkPeoplePage struct {
	Items []*DingTalkPerson `json:"items"`
	Total int64             `json:"total"`
	Page  int               `json:"page"`
	Limit int               `json:"limit"`
}

func dingTalkPeopleQuery(ctx context.Context, cond builder.Cond) db.Session {
	return db.GetEngine(ctx).Table("odm_org_employee").Alias("e").
		Join("LEFT", []string{"user", "u"}, "u.id = e.plm_user_id").
		Where(cond)
}

func ListDingTalkPeople(ctx context.Context, opts OrganizationPeopleOptions) (*DingTalkPeoplePage, error) {
	if opts.DepartmentID < 0 || opts.Unassigned && opts.DepartmentID != 0 {
		return nil, invalidOrg("部门筛选无效")
	}
	if opts.Page < 1 {
		opts.Page = 1
	}
	if opts.Page > 100000 {
		return nil, invalidOrg("页码超过范围")
	}
	if opts.Limit < 1 {
		opts.Limit = 25
	}
	if opts.Limit > 100 {
		opts.Limit = 100
	}
	var cond builder.Cond = builder.Eq{"e.source_type": "dingtalk"}
	if opts.DepartmentID > 0 {
		ids, err := DepartmentIDs(ctx, opts.DepartmentID, opts.Descendants)
		if err != nil {
			return nil, err
		}
		sub := builder.Select("employee_id").From("odm_department_member").Where(builder.In("department_id", ids))
		cond = cond.And(builder.In("e.id", sub))
	}
	if opts.Unassigned {
		cond = cond.And(builder.Eq{"e.department_id": 0})
	}
	if opts.EmploymentStatus != "" {
		if opts.EmploymentStatus != orgActive && opts.EmploymentStatus != orgResigned {
			return nil, invalidOrg("无效的在职状态")
		}
		cond = cond.And(builder.Eq{"e.employment_status": opts.EmploymentStatus})
	}
	if q := strings.TrimSpace(opts.Keyword); q != "" {
		cond = cond.And(builder.Or(builder.Like{"e.name", q}, builder.Like{"e.email", q}, builder.Like{"e.external_user_id", q}, builder.Like{"e.job_number", q}))
	}
	count, err := dingTalkPeopleQuery(ctx, cond).Count()
	if err != nil {
		return nil, err
	}
	result := &DingTalkPeoplePage{Items: []*DingTalkPerson{}, Total: count, Page: opts.Page, Limit: opts.Limit}
	err = dingTalkPeopleQuery(ctx, cond).Select("e.*, COALESCE(u.name, '') AS plm_username").
		Asc("e.name", "e.id").Limit(opts.Limit, (opts.Page-1)*opts.Limit).Find(&result.Items)
	if err != nil {
		return nil, err
	}
	for _, person := range result.Items {
		if err := populateDingTalkDepartments(ctx, person); err != nil {
			return nil, err
		}
	}
	return result, nil
}

func populateDingTalkDepartments(ctx context.Context, person *DingTalkPerson) error {
	person.Departments = []*odm_model.Department{}
	return db.GetEngine(ctx).Table("odm_department").Alias("d").
		Join("INNER", []string{"odm_department_member", "m"}, "m.department_id = d.id").
		Where("m.employee_id = ?", person.ID).Select("d.*").Asc("d.sort_order", "d.id").Find(&person.Departments)
}

func GetDingTalkPerson(ctx context.Context, id int64) (*DingTalkPerson, error) {
	person := &DingTalkPerson{}
	has, err := dingTalkPeopleQuery(ctx, builder.Eq{"e.id": id, "e.source_type": "dingtalk"}).
		Select("e.*, COALESCE(u.name, '') AS plm_username").Get(person)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, invalidOrg("钉钉人员不存在")
	}
	err = populateDingTalkDepartments(ctx, person)
	return person, err
}

// Binding only projects organization relations into UserOrg; no account, role or team mutation occurs.
func BindDingTalkPerson(ctx context.Context, id, userID int64) error {
	if userID < 0 {
		return invalidOrg("用户 ID 无效")
	}
	return withOrganizationWrite(ctx, func(ctx context.Context) error {
		person, err := GetDingTalkPerson(ctx, id)
		if err != nil {
			return err
		}
		settings, err := dingTalkSettings(ctx)
		if err != nil {
			return err
		}
		if settings.LeaseUntil > nowUnix() {
			return dingTalkBusy()
		}
		previous := int64(0)
		if person.PLMUserID != nil {
			previous = *person.PLMUserID
		}
		if previous == userID {
			return nil
		}
		if userID > 0 {
			user, err := organizationUser(ctx, userID)
			if err != nil {
				return err
			}
			if user.Type != user_model.UserTypeIndividual {
				return invalidOrg("只能关联人员账号")
			}
			exists, err := db.GetEngine(ctx).Where("plm_user_id = ? AND id <> ?", userID, id).Exist(new(odm_model.OrganizationEmployee))
			if err != nil {
				return err
			}
			if exists {
				return invalidOrg("该 PLM 账号已关联其他钉钉人员")
			}
			conflicts, err := db.GetEngine(ctx).Where("dingtalk_user_id = ? AND user_id <> ?", person.ExternalUserID, userID).Exist(new(odm_model.UserOrg))
			if err != nil {
				return err
			}
			if conflicts {
				return invalidOrg("钉钉身份已存在其他 PLM 用户映射，请先解除原关联")
			}
		}
		if previous > 0 {
			if err := detachDingTalkIdentity(ctx, previous); err != nil {
				return err
			}
		}
		person.PLMUserID = nil
		if userID > 0 {
			person.PLMUserID = &userID
		}
		if _, err := db.GetEngine(ctx).ID(id).Cols("plm_user_id").Update(person.OrganizationEmployee); err != nil {
			return err
		}
		if err := projectDingTalkIdentities(ctx); err != nil {
			return err
		}
		if err := projectDingTalkLeaders(ctx); err != nil {
			return err
		}
		audit.Record(ctx, audit_model.ODMUserOrganizationChange, nil, "operation", "dingtalk_identity_binding",
			"employee_id", id, "previous_user_id", previous, "user_id", userID)
		return nil
	})
}
