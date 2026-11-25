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

// roleMenuV410 grants one menu resource to one role. A child grant always needs
// its parent chain to be readable, which the service resolves at render time.
type roleMenuV410 struct {
	ID int64 `xorm:"pk autoincr"`

	RoleID int64 `xorm:"NOT NULL UNIQUE(role_menu)"`
	MenuID int64 `xorm:"NOT NULL UNIQUE(role_menu) INDEX"`

	CreatedBy int64 `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
}

func (roleMenuV410) TableName() string { return "odm_role_menu" }

func AddODMRoleMenu(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(roleMenuV410),
	); err != nil {
		return fmt.Errorf("同步角色菜单关系表失败: %w", err)
	}
	return nil
}
