// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// menuResourceTypeV445 adds the menu type and the button permission
// identifier to the registered menu tree, following the common RBAC menu
// table: group, page and button rows live in one table and are granted to
// roles through the same odm_role_menu relation.
type menuResourceTypeV445 struct {
	ID int64 `xorm:"pk autoincr"`

	MenuType string `xorm:"VARCHAR(10) NOT NULL DEFAULT 'page' INDEX"`
	Perms    string `xorm:"VARCHAR(100) NOT NULL DEFAULT '' INDEX"`
}

func (menuResourceTypeV445) TableName() string { return "odm_menu_resource" }

// AddODMMenuResourceTypeAndPerms adds menu_type and perms. Existing rows
// without a page path are groups; the startup sync rewrites every registered
// row from the source registry afterwards.
func AddODMMenuResourceTypeAndPerms(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(menuResourceTypeV445),
	); err != nil {
		return fmt.Errorf("同步菜单资源类型与权限标识列失败: %w", err)
	}
	if _, err := x.Exec("UPDATE odm_menu_resource SET menu_type = ? WHERE path = ''", "group"); err != nil {
		return fmt.Errorf("回填菜单分组类型失败: %w", err)
	}
	return nil
}
