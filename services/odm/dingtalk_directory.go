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

// DingTalkPerson is an API response view, not a database bean.
// Read OrganizationEmployee first so Xorm never infers metadata from a nil embedded pointer.
type DingTalkPerson struct {
	*odm_model.OrganizationEmployee `xorm:"-"`
	PLMUsername string                  `json:"plm_username" xorm:"-"`
	Departments []*odm_model.Department `json:"departments" xorm:"-"`
}

type DingTalkPeoplePage struct {
	Items []*DingTalkPerson `json:"items"`
	Total int64             `json:"total"`
	Page  int               `json:"page"`
	Limit int               `json:"limit"`
}

func dingTalkPeopleQuery(ctx context.Context, cond builder.Cond) db.Session {
	return db.GetEngine(ctx).Table(new(odm_model.OrganizationEmployee)).Alias("e").Where(cond)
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
	return listDingTalkPeopleByCondition(ctx, cond, opts.Page, opts.Limit)
}

func listDingTalkPeopleByCondition(ctx context.Context, cond builder.Cond, page, limit int) (*DingTalkPeoplePage, error) {
	count, err := dingTalkPeopleQuery(ctx, cond).Count(new(odm_model.OrganizationEmployee))
	if err != nil {
		return nil, err
	}
	result := &DingTalkPeoplePage{Items: []*DingTalkPerson{}, Total: count, Page: page, Limit: limit}
	var employees []*odm_model.OrganizationEmployee
	err = dingTalkPeopleQuery(ctx, cond).Select("e.*").
		Asc("e.name", "e.id").Limit(limit, (page-1)*limit).Find(&employees)
	if err != nil {
		return nil, err
	}
	result.Items, err = dingTalkPeopleViews(ctx, employees)
	return result, err
}

// Assemble the response after querying concrete model rows. Unbound employees
// remain valid directory entries even when no PLM account exists.
func dingTalkPeopleViews(ctx context.Context, employees []*odm_model.OrganizationEmployee) ([]*DingTalkPerson, error) {
	userIDs := make([]int64, 0, len(employees))
	for _, employee := range employees {
		if employee.PLMUserID != nil {
			userIDs = append(userIDs, *employee.PLMUserID)
		}
	}
	users, err := user_model.GetUserByIDs(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	usernames := make(map[int64]string, len(users))
	for _, user := range users {
		usernames[user.ID] = user.Name
	}
	people := make([]*DingTalkPerson, 0, len(employees))
	for _, employee := range employees {
		person := &DingTalkPerson{OrganizationEmployee: employee}
		if employee.PLMUserID != nil {
			person.PLMUsername = usernames[*employee.PLMUserID]
		}
		if err := populateDingTalkDepartments(ctx, person); err != nil {
			return nil, err
		}
		people = append(people, person)
	}
	return people, nil
}

func populateDingTalkDepartments(ctx context.Context, person *DingTalkPerson) error {
	person.Departments = []*odm_model.Department{}
	return db.GetEngine(ctx).Table("odm_department").Alias("d").
		Join("INNER", []string{"odm_department_member", "m"}, "m.department_id = d.id").
		Where("m.employee_id = ?", person.ID).Select("d.*").Asc("d.sort_order", "d.id").Find(&person.Departments)
}

func GetDingTalkPerson(ctx context.Context, id int64) (*DingTalkPerson, error) {
	employee, exists, err := db.GetByID[odm_model.OrganizationEmployee](ctx, id)
	if err != nil {
		return nil, err
	}
	if !exists || employee.SourceType != "dingtalk" {
		return nil, invalidOrg("钉钉人员不存在")
	}
	people, err := dingTalkPeopleViews(ctx, []*odm_model.OrganizationEmployee{employee})
	if err != nil {
		return nil, err
	}
	return people[0], nil
}

// Binding only projects organization relations into UserOrg; no account, role or team mutation occurs.
func BindDingTalkPerson(ctx context.Context, id, userID int64) error {
	if userID < 0 {
		return invalidOrg("用户 ID 无效")
	}
	return withOrganizationWrite(ctx, func(ctx context.Context) error {
		return bindDingTalkPerson(ctx, id, userID)
	})
}

func bindDingTalkPerson(ctx context.Context, id, userID int64) error {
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
	// An explicit bind/rebind imports the selected identity's department, supervisor
	// and employment status afresh. Later manual changes are retained by scheduled synchronizations.
	if userID > 0 {
		if _, err := db.GetEngine(ctx).Table(new(odm_model.UserOrg)).Where("user_id = ?", userID).
			Update(map[string]any{"department_override": false, "supervisor_override": false, "employment_override": false}); err != nil {
			return err
		}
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
}

// GetOrganizationDingTalkBinding starts from a PLM account; synchronized people are only an identity source.
func GetOrganizationDingTalkBinding(ctx context.Context, userID int64) (*DingTalkPerson, error) {
	if _, err := organizationUser(ctx, userID); err != nil {
		return nil, err
	}
	employee, exists, err := db.Get[odm_model.OrganizationEmployee](ctx, builder.Eq{"source_type": "dingtalk", "plm_user_id": userID})
	if err != nil || !exists {
		return nil, err
	}
	return GetDingTalkPerson(ctx, employee.ID)
}

func ListOrganizationDingTalkCandidates(ctx context.Context, userID int64, keyword string, page int) (*DingTalkPeoplePage, error) {
	if _, err := organizationUser(ctx, userID); err != nil {
		return nil, err
	}
	if page < 1 || page > 100000 {
		return nil, invalidOrg("页码超过范围")
	}
	if strings.TrimSpace(keyword) == "" {
		return nil, invalidOrg("请输入姓名、工号、手机号或邮箱")
	}
	cond := builder.Eq{"e.source_type": "dingtalk", "e.employment_status": orgActive}.
		And(builder.Or(builder.IsNull{"e.plm_user_id"}, builder.Eq{"e.plm_user_id": userID}))
	if q := strings.TrimSpace(keyword); q != "" {
		cond = cond.And(builder.Or(builder.Like{"e.name", q}, builder.Like{"e.mobile", q},
			builder.Like{"e.email", q}, builder.Like{"e.external_user_id", q}, builder.Like{"e.job_number", q}))
	}
	return listDingTalkPeopleByCondition(ctx, cond, page, 20)
}

// Replace the binding in one transaction. A rejected candidate leaves the old binding intact.
func BindOrganizationDingTalk(ctx context.Context, userID, employeeID int64) error {
	if employeeID < 0 {
		return invalidOrg("钉钉账号无效")
	}
	return withOrganizationWrite(ctx, func(ctx context.Context) error {
		if _, err := organizationUser(ctx, userID); err != nil {
			return err
		}
		settings, err := dingTalkSettings(ctx)
		if err != nil {
			return err
		}
		if settings.LeaseUntil > nowUnix() {
			return dingTalkBusy()
		}
		previous, exists, err := db.Get[odm_model.OrganizationEmployee](ctx, builder.Eq{"source_type": "dingtalk", "plm_user_id": userID})
		if err != nil {
			return err
		}
		if exists && previous.ID == employeeID {
			return nil
		}
		if employeeID > 0 {
			candidate, found, err := db.GetByID[odm_model.OrganizationEmployee](ctx, employeeID)
			if err != nil {
				return err
			}
			if !found || candidate.SourceType != "dingtalk" || candidate.EmploymentStatus != orgActive {
				return invalidOrg("请选择已同步且在职的钉钉账号")
			}
			if candidate.PLMUserID != nil && *candidate.PLMUserID != userID {
				return invalidOrg("该钉钉账号已绑定其他 PLM 账户")
			}
		}
		if exists {
			if err := bindDingTalkPerson(ctx, previous.ID, 0); err != nil {
				return err
			}
		}
		if employeeID == 0 {
			return nil
		}
		return bindDingTalkPerson(ctx, employeeID, userID)
	})
}
