// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"

	audit_model "gitea.dev/models/audit"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/services/audit"
)

// RecordRoleChange writes one audit event for a role change. Metadata pairs are
// passed as key/value arguments so every caller reports the same fields.
func RecordRoleChange(ctx context.Context, doer *user_model.User, role *odm_model.Role, operation string, metadata ...any) {
	if role == nil {
		return
	}
	pairs := make([]any, 0, 6+len(metadata))
	pairs = append(pairs, "operation", operation, "role_code", role.Code, "role_name", role.Name)
	pairs = append(pairs, metadata...)
	audit.RecordAs(ctx, doer, audit_model.ODMRoleChange, nil, pairs...)
}

// RecordUserRoleChange writes one audit event for a user role assignment.
func RecordUserRoleChange(ctx context.Context, doer *user_model.User, target *user_model.User, roleIDs []int64) {
	if target == nil {
		return
	}
	audit.RecordAs(ctx, doer, audit_model.ODMUserRoleChange, nil,
		"user_id", target.ID,
		"user_name", target.Name,
		"role_ids", roleIDs)
}

// RecordMenuResourceChange writes one audit event for a menu switch change.
func RecordMenuResourceChange(ctx context.Context, doer *user_model.User, menu *odm_model.MenuResource, enabled bool) {
	if menu == nil {
		return
	}
	audit.RecordAs(ctx, doer, audit_model.ODMMenuResourceChange, nil,
		"menu_code", menu.Code,
		"menu_name", menu.Name,
		"enabled", enabled)
}
