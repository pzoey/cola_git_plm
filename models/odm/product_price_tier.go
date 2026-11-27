// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

// ProductPriceTier is one MOQ price tier of a product version (T10). Only the
// MOQ and the target gross margin are maintained by people; the unit cost and
// the sale price are always calculated by the system and never stored here.
type ProductPriceTier struct {
	ID               int64 `xorm:"pk autoincr"`
	ProductVersionID int64 `xorm:"NOT NULL INDEX UNIQUE(price_tier_version_moq)"`
	MOQ              int64 `xorm:"'moq' NOT NULL UNIQUE(price_tier_version_moq)"`
	// TargetMarginPercent is the target gross margin in percent (0 <= m < 100),
	// e.g. "25.5" means 25.5%. It is not a cost markup rate.
	TargetMarginPercent string    `xorm:"DECIMAL(9,4) NOT NULL"`
	CreatedBy           int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt           time.Time `xorm:"created"`
	UpdatedAt           time.Time `xorm:"updated"`
}

func (ProductPriceTier) TableName() string { return "odm_product_price_tier" }

func init() {
	db.RegisterModel(new(ProductPriceTier))
}

// ListProductPriceTiers returns a version's price tiers, smallest MOQ first.
func ListProductPriceTiers(ctx context.Context, versionID int64) ([]*ProductPriceTier, error) {
	items := make([]*ProductPriceTier, 0)
	if versionID <= 0 {
		return items, nil
	}
	if err := db.GetEngine(ctx).Where("product_version_id = ?", versionID).Asc("moq").Find(&items); err != nil {
		return nil, fmt.Errorf("ListProductPriceTiers: %w", err)
	}
	return items, nil
}
