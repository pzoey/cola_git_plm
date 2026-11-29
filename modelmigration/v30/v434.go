// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type categorySharedSchemaV434 struct {
	ID                                int64 `xorm:"pk autoincr"`
	MaterialOwnerID                   int64 `xorm:"INDEX NOT NULL DEFAULT 0"`
	MaterialActiveSchemaVersion       int   `xorm:"NOT NULL DEFAULT 0"`
	ProductActiveSchemaVersion        int   `xorm:"NOT NULL DEFAULT 0"`
	ProductVersionActiveSchemaVersion int   `xorm:"NOT NULL DEFAULT 0"`
}

func (categorySharedSchemaV434) TableName() string { return "odm_category" }

// AddODMCategorySharedSchema adds material_owner_id and per-object-type
// active schema version columns on odm_category (T21). New columns only.
func AddODMCategorySharedSchema(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(categorySharedSchemaV434)); err != nil {
		return fmt.Errorf("同步共用分类 Schema 列失败: %w", err)
	}
	return nil
}
