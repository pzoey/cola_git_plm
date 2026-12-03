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
	"time"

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
// and each material's effective unit price (CNY, from its completed
// inquiry; never the material's purchase_price), and each MOQ tier's sale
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
	materials := make([]*odm_model.Material, 0)
	if len(materialIDs) > 0 {
		if err = db.GetEngine(ctx).In("id", materialIDs).Find(&materials); err != nil {
			return nil, err
		}
	}
	materialByID := make(map[int64]*odm_model.Material, len(materials))
	for _, m := range materials {
		materialByID[m.ID] = m
	}
	completed, quotes, open, err := materialEffectivePrices(ctx, materialIDs)
	if err != nil {
		return nil, err
	}

	today := time.Now().Format("2006-01-02")
	result := &ProductVersionCost{
		Lines:    make([]*BOMCostLine, 0, len(boms)),
		Blocking: make([]*BOMCostLine, 0),
		Frozen:   version.ActiveReleaseID > 0,
	}
	total := new(big.Rat)
	for _, b := range boms {
		line := &BOMCostLine{BOMID: b.ID, MaterialID: b.MaterialID, Quantity: b.Quantity, Unit: b.Unit, Remark: b.Remark}
		if m := materialByID[b.MaterialID]; m != nil {
			line.MaterialCode, line.MaterialName = m.MaterialCode, m.MaterialName
		}
		if o := open[b.MaterialID]; o != nil {
			line.OpenInquiryID, line.OpenInquiryCode = o.ID, o.InquiryCode
		}
		quantity, qok := new(big.Rat).SetString(strings.TrimSpace(b.Quantity))
		inquiry := completed[b.MaterialID]
		var quote *odm_model.MaterialInquirySupplier
		if inquiry != nil {
			quote = quotes[inquiry.EffectiveQuoteID]
		}
		switch {
		case !qok || quantity.Sign() <= 0:
			line.Problem = "BOM 用量无效"
		case inquiry == nil || quote == nil:
			if line.OpenInquiryID > 0 {
				line.Problem = "询价中，尚无已完成询价的有效单价"
			} else {
				line.Problem = "未询价，没有有效单价"
			}
		default:
			line.InquiryID, line.InquiryCode, line.QuoteID = inquiry.ID, inquiry.InquiryCode, quote.ID
			line.SupplierName, line.QuoteDate, line.ValidUntil = quote.SupplierName, quote.QuoteDate, quote.ValidUntil
			line.PriceUnit = quote.PriceUnit
			price, pok := new(big.Rat).SetString(strings.TrimSpace(quote.Price))
			switch {
			case quote.Currency != effectiveQuoteCurrency:
				line.Problem = "有效单价不是 " + effectiveQuoteCurrency
			case !pok || price.Sign() <= 0:
				line.Problem = "有效单价无效"
			case quote.ValidUntil != "" && quote.ValidUntil < today:
				line.UnitPrice = formatCostRat(price)
				line.Problem = "有效单价已过有效期（" + quote.ValidUntil + "）"
			default:
				line.UnitPrice = formatCostRat(price)
				pricedQuantity, compatible := quantityInPriceUnit(quantity, b.Unit, quote.PriceUnit)
				switch {
				case strings.TrimSpace(quote.PriceUnit) == "":
					line.Problem = "历史有效报价缺少计价单位，请录入带计价单位的报价修订"
				case !compatible:
					line.Problem = fmt.Sprintf("BOM 单位 %s 与报价计价单位 %s 无法换算", b.Unit, quote.PriceUnit)
				default:
					lineCost := new(big.Rat).Mul(pricedQuantity, price)
					line.LineCost = formatCostRat(lineCost)
					total.Add(total, lineCost)
				}
			}
		}
		if line.Problem != "" {
			result.Blocking = append(result.Blocking, line)
		}
		result.Lines = append(result.Lines, line)
	}
	result.Complete = len(boms) > 0 && len(result.Blocking) == 0
	if result.Complete {
		result.TotalCost = formatCostRat(total)
	}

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
