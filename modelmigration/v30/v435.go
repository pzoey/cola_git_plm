// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type materialSchemaV435 struct {
	ID            int64  `xorm:"pk autoincr"`
	SchemaVersion int    `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON       string `xorm:"TEXT"`
}

func (materialSchemaV435) TableName() string { return "odm_material" }

// AddODMMaterialSchemaFields adds schema_version and ext_json on
// odm_material (T21). New columns only.
func AddODMMaterialSchemaFields(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(materialSchemaV435)); err != nil {
		return fmt.Errorf("同步物料 Schema 列失败: %w", err)
	}
	return nil
}
