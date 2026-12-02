// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"strings"
	"time"

	audit_model "gitea.dev/models/audit"
	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/services/audit"

	"xorm.io/builder"
)

// DepartmentOption is one entry of the department select on the account edit page.
type DepartmentOption struct {
	ID       int64
	Label    string
	Disabled bool
}

// DepartmentOptions flattens the department tree in display order and indents
// child departments. Disabled departments cannot receive new people.
func DepartmentOptions(ctx context.Context) ([]DepartmentOption, error) {
	roots, err := DepartmentTree(ctx)
	if err != nil {
		return nil, err
	}
	options := make([]DepartmentOption, 0)
	var walk func(nodes []*DepartmentInfo, depth int)
	walk = func(nodes []*DepartmentInfo, depth int) {
		for _, node := range nodes {
			label := strings.Repeat("　", depth) + node.Name
			if node.Status != orgActive {
				label += "（已停用）"
			}
			options = append(options, DepartmentOption{ID: node.ID, Label: label, Disabled: node.Status != orgActive})
			walk(node.Children, depth+1)
		}
	}
	walk(roots, 0)
	return options, nil
}

// AccountDingTalkReference is the read-only DingTalk directory view shown on the
// account edit page. It is never written back to DingTalk or to local fields.
type AccountDingTalkReference struct {
	Name             string
	Mobile           string
	Email            string
	JobNumber        string
	Title            string
	SupervisorName   string
	Departments      string
	EmploymentStatus string
	LastSyncedAt     *time.Time
}

// GetAccountDingTalkReference returns nil when the account is not bound to a DingTalk person.
func GetAccountDingTalkReference(ctx context.Context, userID int64) (*AccountDingTalkReference, error) {
	person, err := GetOrganizationDingTalkBinding(ctx, userID)
	if err != nil || person == nil || person.OrganizationEmployee == nil {
		return nil, err
	}
	ref := &AccountDingTalkReference{
		Name: person.Name, Mobile: person.Mobile, Email: person.Email, JobNumber: person.JobNumber, Title: person.Title,
		EmploymentStatus: person.EmploymentStatus, LastSyncedAt: person.LastSyncedAt,
	}
	names := make([]string, 0, len(person.Departments))
	for _, department := range person.Departments {
		names = append(names, department.Name)
	}
	ref.Departments = strings.Join(names, "、")
	if person.SupervisorExternalID != "" {
		manager, found, err := db.Get[odm_model.OrganizationEmployee](ctx, builder.Eq{"source_type": "dingtalk", "external_user_id": person.SupervisorExternalID})
		if err != nil {
			return nil, err
		}
		if found {
			ref.SupervisorName = manager.Name
		}
	}
	return ref, nil
}

// UpdateAccountBusiness saves the business fields of the admin account edit page:
// organization relations, local job fields and the management identity.
// Nothing here calls DingTalk or writes the DingTalk directory mirror.
func UpdateAccountBusiness(ctx context.Context, id int64, isManagement bool, input OrganizationPersonInput) error {
	return withOrganizationWrite(ctx, func(ctx context.Context) error {
		user, err := organizationUser(ctx, id)
		if err != nil {
			return err
		}
		if err := savePersonOrganization(ctx, id, input); err != nil {
			return err
		}
		if isManagement != user.IsManagement {
			if _, err := db.GetEngine(ctx).ID(id).Cols("is_management").
				Update(&user_model.User{IsManagement: isManagement}); err != nil {
				return err
			}
			audit.Record(ctx, audit_model.ODMUserManagementChange, nil, "user_id", id,
				"before", user.IsManagement, "after", isManagement)
		}
		return nil
	})
}
