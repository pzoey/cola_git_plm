// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

// projectOrderLineSourceV432 links a goods line to a lead, a formal release
// and a frozen release price tier, and stores the commercial snapshot.
type projectOrderLineSourceV432 struct {
	ID                 int64  `xorm:"pk autoincr"`
	LeadID             int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ReleaseID          int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ReleasePriceTierID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	DealSnapshot       string `xorm:"TEXT"`
}

func (projectOrderLineSourceV432) TableName() string { return "odm_project_order_line" }

// AddODMOrderLineReleaseSource adds lead_id, release_id, release_price_tier_id
// and deal_snapshot to odm_project_order_line (T12). Goods lines reference a
// formal release price tier (odm_product_release_price_tier.id) and keep a
// commercial snapshot; gift and sample lines do not need a price tier.
// New columns only; existing lines keep 0 and an empty snapshot, and are not
// backfilled (historical associations are not invented).
func AddODMOrderLineReleaseSource(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(projectOrderLineSourceV432)); err != nil {
		return fmt.Errorf("同步订单明细正式发布引用列失败: %w", err)
	}
	return nil
}
