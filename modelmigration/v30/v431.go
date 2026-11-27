// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

// productReleaseCostV431 adds the frozen cost of a formal release.
type productReleaseCostV431 struct {
	ID           int64  `xorm:"pk autoincr"`
	UnitCost     string `xorm:"DECIMAL(18,6) NOT NULL DEFAULT 0"`
	CostSnapshot string `xorm:"TEXT"`
}

func (productReleaseCostV431) TableName() string { return "odm_product_release" }

// productReleasePriceTierV431 is an immutable MOQ price tier of a release.
type productReleasePriceTierV431 struct {
	ID                  int64     `xorm:"pk autoincr"`
	ReleaseID           int64     `xorm:"NOT NULL INDEX UNIQUE(release_price_tier_moq)"`
	MOQ                 int64     `xorm:"'moq' NOT NULL UNIQUE(release_price_tier_moq)"`
	TargetMarginPercent string    `xorm:"DECIMAL(9,4) NOT NULL"`
	UnitCost            string    `xorm:"DECIMAL(18,6) NOT NULL"`
	SalePrice           string    `xorm:"DECIMAL(18,6) NOT NULL"`
	Currency            string    `xorm:"VARCHAR(10) NOT NULL"`
	CreatedAt           time.Time `xorm:"created"`
}

func (productReleasePriceTierV431) TableName() string { return "odm_product_release_price_tier" }

// AddODMProductReleaseCostSnapshot adds odm_product_release.unit_cost and
// cost_snapshot, and creates odm_product_release_price_tier (T11): the cost
// and MOQ price tiers frozen when a formal release is created. New columns
// and a new table only; existing releases keep unit_cost 0 and no snapshot.
func AddODMProductReleaseCostSnapshot(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productReleaseCostV431)); err != nil {
		return fmt.Errorf("同步正式发布成本快照列失败: %w", err)
	}
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productReleasePriceTierV431)); err != nil {
		return fmt.Errorf("创建正式发布价格档快照表失败: %w", err)
	}
	return nil
}
