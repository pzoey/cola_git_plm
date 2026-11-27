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

// productPriceTierV430 is one MOQ price tier of a product version.
type productPriceTierV430 struct {
	ID                  int64     `xorm:"pk autoincr"`
	ProductVersionID    int64     `xorm:"NOT NULL INDEX UNIQUE(price_tier_version_moq)"`
	MOQ                 int64     `xorm:"'moq' NOT NULL UNIQUE(price_tier_version_moq)"`
	TargetMarginPercent string    `xorm:"DECIMAL(9,4) NOT NULL"`
	CreatedBy           int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt           time.Time `xorm:"created"`
	UpdatedAt           time.Time `xorm:"updated"`
}

func (productPriceTierV430) TableName() string { return "odm_product_price_tier" }

// AddODMProductPriceTier creates odm_product_price_tier (T10): MOQ price tiers
// of a product version, unique per (product_version_id, moq), storing only the
// target gross margin. Unit cost and sale price are calculated, not stored.
// New table only; no existing data is changed.
func AddODMProductPriceTier(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productPriceTierV430)); err != nil {
		return fmt.Errorf("创建产品版本价格档表失败: %w", err)
	}
	return nil
}
