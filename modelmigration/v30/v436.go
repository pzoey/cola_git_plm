// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type productSchemaV436 struct {
	ID            int64  `xorm:"pk autoincr"`
	SchemaVersion int    `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON       string `xorm:"TEXT"`
}

func (productSchemaV436) TableName() string { return "odm_product" }

type productVersionSchemaV436 struct {
	ID               int64  `xorm:"pk autoincr"`
	SchemaCategoryID int64  `xorm:"INDEX NOT NULL DEFAULT 0"`
	SchemaVersion    int    `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON          string `xorm:"TEXT"`
}

func (productVersionSchemaV436) TableName() string { return "odm_product_version" }

// AddODMProductSchemaFields adds schema_version and ext_json on odm_product,
// and schema_category_id, schema_version and ext_json on odm_product_version
// (T21). New columns only.
func AddODMProductSchemaFields(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productSchemaV436)); err != nil {
		return fmt.Errorf("同步产品主档 Schema 列失败: %w", err)
	}
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productVersionSchemaV436)); err != nil {
		return fmt.Errorf("同步产品版本 Schema 列失败: %w", err)
	}
	return nil
}
