// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// userRoleV408 links an existing user account with a role. It never creates a
// second login identity: user_id always points at the Gitea user table.
type userRoleV408 struct {
	ID int64 `xorm:"pk autoincr"`

	UserID int64 `xorm:"NOT NULL UNIQUE(user_role)"`
	RoleID int64 `xorm:"NOT NULL UNIQUE(user_role) INDEX"`

	CreatedBy int64 `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
}

func (userRoleV408) TableName() string { return "odm_user_role" }

func AddODMUserRole(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(userRoleV408),
	); err != nil {
		return fmt.Errorf("同步用户角色关系表失败: %w", err)
	}
	return nil
}
