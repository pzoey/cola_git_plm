// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	audit_model "gitea.dev/models/audit"
	"gitea.dev/models/auth"
	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/util"
	"gitea.dev/services/audit"

	"xorm.io/builder"
)

var ErrOrganizationAdminRequired = errors.New("仅系统管理员可以管理组织用户的 Token 和数字员工信息")

func requireOrganizationAdmin(actor *user_model.User) error {
	if actor == nil || actor.ID <= 0 || !actor.IsActive || actor.ProhibitLogin || !user_model.DoerIsSiteAdminFullAccess(actor) {
		return ErrOrganizationAdminRequired
	}
	return nil
}

// OrganizationToken deliberately omits the stored hash, salt and token suffix.
type OrganizationToken struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Status    string    `json:"status"`
	Token     string    `json:"token,omitempty"` // creation response only
}

func organizationTokenInfo(token *auth.AccessToken, user *user_model.User) *OrganizationToken {
	status := "active"
	if !user.IsActive || user.ProhibitLogin {
		status = "account_disabled"
	}
	return &OrganizationToken{ID: token.ID, Name: token.Name, CreatedAt: token.CreatedUnix.AsTime(), Status: status}
}

type OrganizationTokenPage struct {
	Items []*OrganizationToken `json:"items"`
	Total int64                `json:"total"`
	Page  int                  `json:"page"`
	Limit int                  `json:"limit"`
}

type organizationTokenOptions struct {
	auth.ListAccessTokensOptions
}

func (organizationTokenOptions) ToOrders() string { return "created_unix DESC, id DESC" }

func organizationAccountPage(page, limit int) (int, int) {
	return min(max(page, 1), 100000), min(max(limit, 1), 100)
}

func ListOrganizationTokens(ctx context.Context, actor *user_model.User, userID int64, page, limit int) (*OrganizationTokenPage, error) {
	if err := requireOrganizationAdmin(actor); err != nil {
		return nil, err
	}
	user, err := organizationUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	page, limit = organizationAccountPage(page, limit)
	rows, total, err := db.FindAndCount[auth.AccessToken](ctx, organizationTokenOptions{
		ListAccessTokensOptions: auth.ListAccessTokensOptions{
			UserID: userID, ListOptions: db.ListOptions{Page: page, PageSize: limit},
		},
	})
	if err != nil {
		return nil, err
	}
	result := &OrganizationTokenPage{Items: make([]*OrganizationToken, 0, len(rows)), Total: total, Page: page, Limit: limit}
	for _, row := range rows {
		result.Items = append(result.Items, organizationTokenInfo(row, user))
	}
	return result, nil
}

func CreateOrganizationToken(ctx context.Context, actor *user_model.User, userID int64, name string) (*OrganizationToken, error) {
	if err := requireOrganizationAdmin(actor); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 255 {
		return nil, invalidOrg("Token 名称必填，最多 255 字")
	}
	var result *OrganizationToken
	err := withOrganizationWrite(ctx, func(ctx context.Context) error {
		user, err := organizationUser(ctx, userID)
		if err != nil {
			return err
		}
		// Scope unlocks API categories. Native account privileges and PLM team/RBAC
		// checks still use the target user loaded by the existing token authenticator.
		token := &auth.AccessToken{UID: userID, Name: name, Scope: auth.AccessTokenScopeAll}
		exists, err := auth.AccessTokenByNameExists(ctx, token)
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("该用户已使用此 Token 名称: %w", util.ErrAlreadyExist)
		}
		if err := auth.NewAccessToken(ctx, token); err != nil {
			return err
		}
		audit.RecordAs(ctx, actor, audit_model.UserAccessTokenAdd, user,
			"token", token.Name, "token_scope", token.Scope, "token_id", token.ID, "user_id", userID)
		result = organizationTokenInfo(token, user)
		result.Token = token.Token
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func RevokeOrganizationToken(ctx context.Context, actor *user_model.User, userID, tokenID int64) error {
	if err := requireOrganizationAdmin(actor); err != nil {
		return err
	}
	if tokenID <= 0 {
		return invalidOrg("Token ID 无效")
	}
	return withOrganizationWrite(ctx, func(ctx context.Context) error {
		user, err := organizationUser(ctx, userID)
		if err != nil {
			return err
		}
		token, err := auth.GetAccessTokenByID(ctx, tokenID, userID)
		if err != nil {
			return err
		}
		if err := auth.DeleteAccessTokenByID(ctx, tokenID, userID); err != nil {
			return err
		}
		audit.RecordAs(ctx, actor, audit_model.UserAccessTokenRemove, user,
			"token", token.Name, "token_id", tokenID, "user_id", userID)
		return nil
	})
}

type DigitalEmployeeInfo struct {
	odm_model.DigitalEmployee `xorm:"extends"`
	Username                 string `json:"username"`
	FullName                 string `json:"full_name"`
}

type DigitalEmployeePage struct {
	Items []*DigitalEmployeeInfo `json:"items"`
	Total int64                  `json:"total"`
	Page  int                    `json:"page"`
	Limit int                    `json:"limit"`
}

func ListDigitalEmployees(ctx context.Context, actor *user_model.User, keyword string, page, limit int) (*DigitalEmployeePage, error) {
	if err := requireOrganizationAdmin(actor); err != nil {
		return nil, err
	}
	page, limit = organizationAccountPage(page, limit)
	var cond builder.Cond = builder.Eq{"u.type": user_model.UserTypeIndividual}
	if q := strings.ToLower(strings.TrimSpace(keyword)); q != "" {
		cond = cond.And(builder.Or(builder.Like{"LOWER(e.name)", q}, builder.Like{"u.lower_name", q}, builder.Like{"LOWER(u.full_name)", q}))
	}
	query := func() db.Session {
		return db.GetEngine(ctx).Table("odm_digital_employee").Alias("e").
			Join("INNER", []string{"user", "u"}, "u.id = e.user_id").Where(cond)
	}
	total, err := query().Count()
	if err != nil {
		return nil, err
	}
	result := &DigitalEmployeePage{Items: []*DigitalEmployeeInfo{}, Total: total, Page: page, Limit: limit}
	err = query().Select("e.*, u.name AS username, u.full_name").Desc("e.updated_at", "e.id").
		Limit(limit, (page-1)*limit).Find(&result.Items)
	return result, err
}

func GetDigitalEmployee(ctx context.Context, actor *user_model.User, userID int64) (*DigitalEmployeeInfo, error) {
	if err := requireOrganizationAdmin(actor); err != nil {
		return nil, err
	}
	user, err := organizationUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	row := odm_model.DigitalEmployee{UserID: userID}
	if _, err := db.GetEngine(ctx).Where("user_id = ?", userID).Get(&row); err != nil {
		return nil, err
	}
	return &DigitalEmployeeInfo{DigitalEmployee: row, Username: user.Name, FullName: user.FullName}, nil
}

type DigitalEmployeeInput struct {
	Enabled   *bool   `json:"enabled"`
	Name      *string `json:"name"`
	Summary   *string `json:"summary"`
	Skills    *string `json:"skills"`
	Scenarios *string `json:"scenarios"`
	Notes     *string `json:"notes"`
}

func SaveDigitalEmployee(ctx context.Context, actor *user_model.User, userID int64, input DigitalEmployeeInput) (*DigitalEmployeeInfo, error) {
	if err := requireOrganizationAdmin(actor); err != nil {
		return nil, err
	}
	var result *DigitalEmployeeInfo
	err := withOrganizationWrite(ctx, func(ctx context.Context) error {
		info, err := GetDigitalEmployee(ctx, actor, userID)
		if err != nil {
			return err
		}
		row := &info.DigitalEmployee
		assignOrgField(&row.Enabled, input.Enabled)
		assignOrgField(&row.Name, input.Name)
		assignOrgField(&row.Summary, input.Summary)
		assignOrgField(&row.Skills, input.Skills)
		assignOrgField(&row.Scenarios, input.Scenarios)
		assignOrgField(&row.Notes, input.Notes)
		row.Name = strings.TrimSpace(row.Name)
		if utf8.RuneCountInString(row.Name) > 255 || utf8.RuneCountInString(row.Summary) > 2000 ||
			utf8.RuneCountInString(row.Skills) > 12000 || utf8.RuneCountInString(row.Scenarios) > 2000 || utf8.RuneCountInString(row.Notes) > 2000 {
			return invalidOrg("名称最多 255 字，技能描述最多 12000 字，其他文本各最多 2000 字")
		}
		if row.Enabled && (row.Name == "" || strings.TrimSpace(row.Skills) == "") {
			return invalidOrg("启用数字员工时必须填写名称和技能描述")
		}
		row.UpdatedBy = actor.ID
		if row.ID == 0 {
			err = db.Insert(ctx, row)
		} else {
			_, err = db.GetEngine(ctx).Where("id = ? AND user_id = ?", row.ID, userID).
				Cols("enabled", "name", "summary", "skills", "scenarios", "notes", "updated_by").Update(row)
		}
		if err != nil {
			return err
		}
		user, err := organizationUser(ctx, userID)
		if err != nil {
			return err
		}
		audit.RecordAs(ctx, actor, audit_model.ODMDigitalEmployeeChange, user,
			"user_id", userID, "digital_employee_id", row.ID, "enabled", row.Enabled)
		result = info
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
