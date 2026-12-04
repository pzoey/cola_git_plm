// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// costDisplayScale is the number of decimals used to display calculated
// amounts. Calculation itself is exact (big.Rat); the final rounding and
// precision rules are not confirmed yet (PRD §24.5).
const costDisplayScale = 6

// BOMCostLine is one formal BOM line with its effective unit price.
type BOMCostLine struct {
	BOMID        int64
	MaterialID   int64
	MaterialCode string
	MaterialName string
	Quantity     string
	Remark       string
	Unit         string

	// The completed inquiry whose effective quote supplies the unit price.
	InquiryID    int64
	InquiryCode  string
	QuoteID      int64
	SupplierName string
	QuoteDate    string
	ValidUntil   string
	UnitPrice    string
	PriceUnit    string
	LineCost     string
	EstimatedUnitPrice string
	ActualUnitPrice, ActualPriceUnit, ActualCurrency string
	ActualProblem string
	PriceSource string // actual, estimate, or empty when no price is usable

	// A processing inquiry of the material, when there is one.
	OpenInquiryID   int64
	OpenInquiryCode string

	// Problem is empty when the line has a usable effective unit price.
	Problem string
}

// PriceTierView is a price tier with its system-calculated amounts. UnitCost
// and SalePrice are empty while the BOM cost is incomplete.
type PriceTierView struct {
	*odm_model.ProductPriceTier
	UnitCost  string
	SalePrice string
}

// ProductVersionCost is the BOM cost and price tiers of a product version.
type ProductVersionCost struct {
	Lines    []*BOMCostLine
	Blocking []*BOMCostLine
	// TotalCost is the unit product cost in CNY; empty when incomplete.
	TotalCost string
	Complete  bool
	HasEstimates bool
	Tiers     []*PriceTierView
	// Frozen is true while a formal release of the version awaits approval.
	Frozen bool
}

func formatCostRat(r *big.Rat) string {
	s := r.FloatString(costDisplayScale)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

// materialEffectivePrices returns, per material, the effective quote of its
// newest completed inquiry that has one.
func materialEffectivePrices(ctx context.Context, materialIDs []int64) (map[int64]*odm_model.MaterialInquiry, map[int64]*odm_model.MaterialInquirySupplier, map[int64]*odm_model.MaterialInquiry, error) {
	completed := map[int64]*odm_model.MaterialInquiry{}
	quotes := map[int64]*odm_model.MaterialInquirySupplier{}
	open := map[int64]*odm_model.MaterialInquiry{}
	if len(materialIDs) == 0 {
		return completed, quotes, open, nil
	}
	inquiries := make([]*odm_model.MaterialInquiry, 0)
	if err := db.GetEngine(ctx).In("material_id", materialIDs).
		In("status", odm_model.MaterialInquiryCompleted, odm_model.MaterialInquiryProcessing).
		Desc("id").Find(&inquiries); err != nil {
		return nil, nil, nil, err
	}
	quoteIDs := make([]int64, 0)
	for _, inquiry := range inquiries {
		switch inquiry.Status {
		case odm_model.MaterialInquiryProcessing:
			if open[inquiry.MaterialID] == nil {
				open[inquiry.MaterialID] = inquiry
			}
		case odm_model.MaterialInquiryCompleted:
			if inquiry.EffectiveQuoteID > 0 && completed[inquiry.MaterialID] == nil {
				completed[inquiry.MaterialID] = inquiry
				quoteIDs = append(quoteIDs, inquiry.EffectiveQuoteID)
			}
		}
	}
	if len(quoteIDs) > 0 {
		rows := make([]*odm_model.MaterialInquirySupplier, 0)
		if err := db.GetEngine(ctx).In("id", quoteIDs).Find(&rows); err != nil {
			return nil, nil, nil, err
		}
		for _, q := range rows {
			quotes[q.ID] = q
		}
	}
	return completed, quotes, open, nil
}

// GetProductVersionCost calculates the version's BOM cost from the formal BOM
// and each material's effective quote, falling back to its BOM estimate
// when a usable actual quote is unavailable (never material.purchase_price), and each MOQ tier's sale
// price = cost / (1 - target margin).
func GetProductVersionCost(ctx context.Context, doer *user_model.User, productID, versionID int64) (*ProductVersionCost, error) {
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return nil, err
	}
	return calculateVersionCost(ctx, versionID)
}

// calculateVersionCost does the calculation of GetProductVersionCost without
// a permission check; callers check access. It is also used by the formal
// release gate and snapshot (T11).
func calculateVersionCost(ctx context.Context, versionID int64) (*ProductVersionCost, error) {
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil {
		return nil, err
	}
	boms, err := odm_model.ListBOM(ctx, versionID)
	if err != nil {
		return nil, err
	}
	materialIDs := make([]int64, 0, len(boms))
	for _, b := range boms {
		materialIDs = append(materialIDs, b.MaterialID)
	}
	materials, err := odm_model.GetMaterialsByIDs(ctx, materialIDs)
	if err != nil {
		return nil, err
	}
	lines := make([]*BOMCostLine, 0, len(boms))
	for _, b := range boms {
		line := &BOMCostLine{
			BOMID: b.ID, MaterialID: b.MaterialID, Quantity: b.Quantity, Unit: b.Unit,
			Remark: b.Remark, EstimatedUnitPrice: b.EstimatedUnitPrice,
		}
		if material := materials[b.MaterialID]; material != nil {
			line.MaterialCode, line.MaterialName = material.MaterialCode, material.MaterialName
		}
		lines = append(lines, line)
	}
	result, total, err := priceBOMCostLines(ctx, lines)
	if err != nil {
		return nil, err
	}
	result.Frozen = version.ActiveReleaseID > 0

	tiers, err := odm_model.ListProductPriceTiers(ctx, versionID)
	if err != nil {
		return nil, err
	}
	result.Tiers = make([]*PriceTierView, 0, len(tiers))
	hundred := big.NewRat(100, 1)
	for _, tier := range tiers {
		view := &PriceTierView{ProductPriceTier: tier}
		margin, ok := new(big.Rat).SetString(strings.TrimSpace(tier.TargetMarginPercent))
		if result.Complete && ok && margin.Sign() >= 0 && margin.Cmp(hundred) < 0 {
			view.UnitCost = result.TotalCost
			// sale = cost / (1 - m/100) = cost * 100 / (100 - m)
			denominator := new(big.Rat).Sub(hundred, margin)
			sale := new(big.Rat).Mul(total, hundred)
			sale.Quo(sale, denominator)
			view.SalePrice = formatCostRat(sale)
		}
		result.Tiers = append(result.Tiers, view)
	}
	return result, nil
}

// targetMarginPattern accepts 0 to 99.9999 (percent, at most 4 decimals), so
// the margin is always below 100%.
var targetMarginPattern = regexp.MustCompile(`^\d{1,2}(\.\d{1,4})?$`)

// ensurePriceTierEditable checks write access and that no formal release of
// the version is awaiting approval.
func ensurePriceTierEditable(ctx context.Context, doer *user_model.User, productID, versionID int64) error {
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return err
	}
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil {
		return err
	}
	if version.ActiveReleaseID > 0 {
		return fmt.Errorf("当前版本正式发布审批中，不能修改价格档")
	}
	return nil
}

// AddProductPriceTier adds a MOQ tier with its target gross margin (percent).
// The sale price is never entered; it is always calculated.
func AddProductPriceTier(ctx context.Context, doer *user_model.User, productID, versionID int64, moqText, marginText string) error {
	moq, err := strconv.ParseInt(strings.TrimSpace(moqText), 10, 64)
	if err != nil || moq <= 0 || moq > 1000000000 {
		return fmt.Errorf("MOQ 须为正整数")
	}
	margin := strings.TrimSpace(marginText)
	if !targetMarginPattern.MatchString(margin) {
		return fmt.Errorf("目标毛利率须为 0 到 100 之间（不含 100）的百分比，最多 4 位小数")
	}
	return db.WithTx(ctx, func(tx context.Context) error {
		if err := ensurePriceTierEditable(tx, doer, productID, versionID); err != nil {
			return err
		}
		exists, err := db.GetEngine(tx).Where("product_version_id = ? AND moq = ?", versionID, moq).Exist(new(odm_model.ProductPriceTier))
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("MOQ %d 的价格档已存在，如需调整请先删除", moq)
		}
		tier := &odm_model.ProductPriceTier{ProductVersionID: versionID, MOQ: moq, TargetMarginPercent: margin, CreatedBy: doer.ID}
		if _, err = db.GetEngine(tx).Insert(tier); err != nil {
			return fmt.Errorf("保存价格档失败（MOQ 可能重复）: %w", err)
		}
		return nil
	})
}

// DeleteProductPriceTier removes one MOQ tier of the version.
func DeleteProductPriceTier(ctx context.Context, doer *user_model.User, productID, versionID, tierID int64) error {
	return db.WithTx(ctx, func(tx context.Context) error {
		if err := ensurePriceTierEditable(tx, doer, productID, versionID); err != nil {
			return err
		}
		affected, err := db.GetEngine(tx).Where("id = ? AND product_version_id = ?", tierID, versionID).Delete(new(odm_model.ProductPriceTier))
		if err != nil {
			return err
		}
		if affected == 0 {
			return fmt.Errorf("价格档不存在")
		}
		return nil
	})
}
