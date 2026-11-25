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

// roleV407 is the RBAC role. Built-in roles are seeded by the startup
// initialization with is_system = true; custom roles are maintained by
// administrators. Menus are attached through odm_role_menu.
type roleV407 struct {
	ID int64 `xorm:"pk autoincr"`

	Code        string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Name        string `xorm:"VARCHAR(255) NOT NULL"`
	Description string `xorm:"VARCHAR(1000)"`

	Enabled   bool `xorm:"NOT NULL DEFAULT true"`
	IsSystem  bool `xorm:"NOT NULL DEFAULT false"`
	SortOrder int  `xorm:"NOT NULL DEFAULT 0 INDEX"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (roleV407) TableName() string { return "odm_role" }

func AddODMRole(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(roleV407),
	); err != nil {
		return fmt.Errorf("同步角色表失败: %w", err)
	}
	return nil
}
