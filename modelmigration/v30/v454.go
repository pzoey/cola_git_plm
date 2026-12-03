// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type businessObjectColumnV454 struct {
	ID                 int64  `xorm:"pk autoincr"`
	SchemaDefinitionID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SchemaCategoryID   int64  `xorm:"NOT NULL DEFAULT 0"`
	SchemaVersion      int    `xorm:"NOT NULL DEFAULT 0"`
	SchemaFieldKey     string `xorm:"VARCHAR(64)"`
	SchemaUnit         string `xorm:"TEXT"`
}

func (businessObjectColumnV454) TableName() string { return "odm_business_object_column" }

func AddODMSchemaColumnReferences(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(businessObjectColumnV454)); err != nil {
		return fmt.Errorf("同步业务对象字段的 Schema 来源列失败: %w", err)
	}
	return nil
}
