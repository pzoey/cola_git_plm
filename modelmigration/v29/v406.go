// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// dataRightConfigV406 is the per-object data visibility configuration. Rows are
// seeded by the startup initialization and then maintained by administrators;
// the migration only creates the table and its unique object code.
type dataRightConfigV406 struct {
	ID int64 `xorm:"pk autoincr"`

	ObjectCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`

	Visibility string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'all'"`
	Enabled    bool   `xorm:"NOT NULL DEFAULT true"`

	UpdatedBy int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (dataRightConfigV406) TableName() string { return "odm_data_right_config" }

func AddODMDataRightConfig(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(dataRightConfigV406),
	); err != nil {
		return fmt.Errorf("同步数据权限配置表失败: %w", err)
	}
	return nil
}
