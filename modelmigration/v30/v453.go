// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// productReleaseV453 adds the product version extension snapshot of a
// release: Schema category, Schema version and ext_json at release creation.
type productReleaseV453 struct {
	ID               int64  `xorm:"pk autoincr"`
	SchemaCategoryID int64  `xorm:"NOT NULL DEFAULT 0"`
	SchemaVersion    int    `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON          string `xorm:"TEXT"`
}

func (productReleaseV453) TableName() string { return "odm_product_release" }

// AddODMProductReleaseExtSnapshot adds the extension snapshot columns to
// odm_product_release. Existing releases keep 0 / empty: they were created
// before the snapshot existed and show no frozen version fields.
func AddODMProductReleaseExtSnapshot(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productReleaseV453)); err != nil {
		return fmt.Errorf("同步正式发布扩展字段快照列失败: %w", err)
	}
	return nil
}
