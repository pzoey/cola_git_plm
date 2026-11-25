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

// menuResourceV409 is the registered menu tree. Rows are inserted and updated by
// the startup sync from the source registry; administrators may only enable or
// disable a registered row and never create a menu without a real page.
type menuResourceV409 struct {
	ID int64 `xorm:"pk autoincr"`

	Code       string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Name       string `xorm:"VARCHAR(255) NOT NULL"`
	ParentCode string `xorm:"VARCHAR(100) NOT NULL DEFAULT '' INDEX"`

	Path         string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Icon         string `xorm:"VARCHAR(100)"`
	ComponentKey string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`

	Description string `xorm:"VARCHAR(1000)"`

	SortOrder  int  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Enabled    bool `xorm:"NOT NULL DEFAULT true"`
	Registered bool `xorm:"NOT NULL DEFAULT true INDEX"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (menuResourceV409) TableName() string { return "odm_menu_resource" }

func AddODMMenuResource(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(menuResourceV409),
	); err != nil {
		return fmt.Errorf("同步菜单资源表失败: %w", err)
	}
	return nil
}
