// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

// productVersionSourceV433 records the baseline used to create a
// parallel configuration version (T08).
type productVersionSourceV433 struct {
	ID              int64  `xorm:"pk autoincr"`
	SourceVersionID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SourceCommitSHA string `xorm:"VARCHAR(64) NOT NULL DEFAULT '' INDEX"`
}

func (productVersionSourceV433) TableName() string { return "odm_product_version" }

// AddODMProductVersionSource adds odm_product_version.source_version_id
// and source_commit_sha (T08). New columns only; existing rows keep 0
// and an empty SHA, and are not backfilled.
func AddODMProductVersionSource(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productVersionSourceV433)); err != nil {
		return fmt.Errorf("同步产品配置来源列失败: %w", err)
	}
	return nil
}
