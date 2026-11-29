// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type productCurrentReleaseV437 struct {
	ID               int64 `xorm:"pk autoincr"`
	CurrentReleaseID int64 `xorm:"INDEX NOT NULL DEFAULT 0"`
}

func (productCurrentReleaseV437) TableName() string { return "odm_product" }

// AddODMProductCurrentRelease adds odm_product.current_release_id (T21).
// New column only; existing products keep 0 and are not backfilled.
func AddODMProductCurrentRelease(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productCurrentReleaseV437)); err != nil {
		return fmt.Errorf("同步产品当前正式发布指针列失败: %w", err)
	}
	return nil
}
