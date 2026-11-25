// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// userManagementFlagV405 adds the management identity flag to the existing
// Gitea user table. It is a plain attribute, so revoking it takes effect on the
// next authorization decision and no historical value is kept.
type userManagementFlagV405 struct {
	ID           int64 `xorm:"pk autoincr"`
	IsManagement bool  `xorm:"NOT NULL DEFAULT false"`
}

func (userManagementFlagV405) TableName() string { return "user" }

func AddUserManagementFlag(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(userManagementFlagV405),
	); err != nil {
		return fmt.Errorf("同步用户管理层标记失败: %w", err)
	}
	return nil
}
