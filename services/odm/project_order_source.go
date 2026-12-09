// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// OrderLineDealSnapshot is the commercial snapshot frozen on a goods line
// (T12). Later changes to cost or price tiers do not overwrite it.
type OrderLineDealSnapshot struct {
	Currency            string `json:"currency"`
	CapturedAt          string `json:"captured_at"`
	LeadID              int64  `json:"lead_id"`
	LeadCode            string `json:"lead_code"`
	LeadName            string `json:"lead_name"`
	ProductID           int64  `json:"product_id"`
	ProductCode         string `json:"product_code"`
	ProductName         string `json:"product_name"`
	ProductVersionID    int64  `json:"product_version_id"`
	VersionCode         string `json:"version_code"`
	ReleaseID           int64  `json:"release_id"`
	ReleaseVersion      string `json:"release_version"`
	GitTag              string `json:"git_tag"`
	CommitSHA           string `json:"commit_sha"`
	PriceTierID         int64  `json:"price_tier_id"`
	MOQ                 int64  `json:"moq"`
	TargetMarginPercent string `json:"target_margin_percent"`
	UnitCost            string `json:"unit_cost"`
	SalePrice           string `json:"sale_price"`
}

// OrderPriceSource is one selectable (lead, formal release, price tier)
// combination for a goods line.
type OrderPriceSource struct {
	LeadID, ProductID, ReleaseID, PriceTierID int64
	LeadCode, LeadName                        string
	ProductCode, ProductName                  string
	ReleaseVersion, GitTag                    string
	BranchName                                string
	MOQ                                       int64
	TargetMarginPercent, UnitCost, SalePrice  string
	Currency                                  string
	Value, Label                              string
}

func goodsSourceValue(leadID, tierID int64) string {
	if leadID <= 0 || tierID <= 0 {
		return ""
	}
	return fmt.Sprintf("%d:%d", leadID, tierID)
}

func parseGoodsSource(value string) (int64, int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, 0, nil
	}
	parts := strings.Split(value, ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("请选择有效的正式发布价格档")
	}
	leadID, err1 := strconv.ParseInt(parts[0], 10, 64)
	tierID, err2 := strconv.ParseInt(parts[1], 10, 64)
	if err1 != nil || err2 != nil || leadID <= 0 || tierID <= 0 {
		return 0, 0, fmt.Errorf("请选择有效的正式发布价格档")
	}
	return leadID, tierID, nil
}

// decimalToUnits converts a decimal string to a fixed-point integer with the
// given number of places, rounding half away from zero.
func decimalToUnits(value string, places int) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		value = "0"
	}
	r, ok := new(big.Rat).SetString(value)
	if !ok || r.Sign() < 0 {
		return 0, fmt.Errorf("数值格式不正确")
	}
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil)
	scaled := new(big.Rat).Mul(r, new(big.Rat).SetInt(scale))
	num, den := scaled.Num(), scaled.Denom()
	quot, rem := new(big.Int).QuoRem(new(big.Int).Set(num), den, new(big.Int))
	twice := new(big.Int).Lsh(new(big.Int).Abs(rem), 1)
	if twice.Cmp(den) >= 0 {
		if scaled.Sign() >= 0 {
			quot.Add(quot, big.NewInt(1))
		} else {
			quot.Sub(quot, big.NewInt(1))
		}
	}
	if !quot.IsInt64() || quot.Sign() < 0 || quot.Int64() > 9000000000000000 {
		return 0, fmt.Errorf("数值过大")
	}
	return quot.Int64(), nil
}

// bindOrderLineSource uses the priced formal release of the order's own lead.
// Gifts retain the selected product and release, but never carry a charge.
func bindOrderLineSource(ctx context.Context, doer *user_model.User, order *odm_model.ProjectOrder, line *odm_model.ProjectOrderLine, input OrderLineInput) error {
	leadID, tierID, err := parseGoodsSource(input.GoodsSource)
	if err != nil {
		return err
	}
	if order.LeadID <= 0 || leadID != order.LeadID || tierID <= 0 {
		return fmt.Errorf("请选择本线索产品的正式发布价格档")
	}
	if line.ItemType == "goods" && order.Currency != effectiveQuoteCurrency {
		return fmt.Errorf("商品行单价取自正式发布价格档（%s）。销售币种换算规则尚未确认，目前只允许人民币订单引用价格档", effectiveQuoteCurrency)
	}
	lead, err := GetReadableLead(ctx, doer, leadID)
	if err != nil {
		return fmt.Errorf("不能引用该线索：%w", err)
	}
	if lead.ProjectID != order.ProjectID {
		return fmt.Errorf("只能引用本机会点下的线索")
	}
	if order.CustomerID > 0 && lead.CustomerID != order.CustomerID {
		return fmt.Errorf("线索客户与订单客户不一致")
	}
	if lead.ProductID <= 0 {
		return fmt.Errorf("该线索尚未绑定产品仓库，没有可引用的正式发布")
	}
	tier, err := odm_model.GetProductReleasePriceTierByID(ctx, tierID)
	if err != nil {
		return err
	}
	if err := EnsureCanReadData(ctx, doer, "product_release", tier.ReleaseID); err != nil {
		return fmt.Errorf("无权引用该正式发布: %w", err)
	}
	release, err := GetProductReleaseByID(ctx, tier.ReleaseID)
	if err != nil {
		return err
	}
	if err := EnsureCanReadProductVersionData(ctx, doer, release.ProductVersionID); err != nil {
		return err
	}
	if release.ReleaseStatus != odm_model.ProductReleaseReleased || strings.TrimSpace(release.GitTag) == "" {
		return fmt.Errorf("只能引用已正式发布的版本，不能引用审批中或已拒绝的发布")
	}
	if strings.TrimSpace(tier.SalePrice) == "" {
		return fmt.Errorf("该正式发布没有价格档快照，不能作为订单依据")
	}
	if tier.Currency != "" && tier.Currency != effectiveQuoteCurrency {
		return fmt.Errorf("价格档币种必须为 %s", effectiveQuoteCurrency)
	}
	version, err := odm_model.GetProductVersionByID(ctx, release.ProductVersionID)
	if err != nil {
		return err
	}
	if version.ProductID != lead.ProductID || version.BranchID <= 0 || strings.TrimSpace(version.BranchName) == "" {
		return fmt.Errorf("所选价格档不属于该线索绑定的产品仓库")
	}
	product, err := odm_model.GetProductByID(ctx, version.ProductID)
	if err != nil {
		return err
	}
	units, err := decimalToUnits(tier.SalePrice, 4)
	if err != nil || units <= 0 {
		return fmt.Errorf("该正式发布价格档没有有效售价")
	}
	salePrice := tier.SalePrice
	line.UnitPriceUnits, line.OriginalPriceUnits = units, units
	if line.ItemType == "gift" {
		line.UnitPriceUnits, line.OriginalPriceUnits = 0, 0
		salePrice = "0"
	}
	line.LeadID, line.ReleaseID, line.ReleasePriceTierID = lead.ID, release.ID, tier.ID
	line.ProductCode, line.ProductName = product.ProductCode, product.ProductName
	snapshot := &OrderLineDealSnapshot{
		Currency:            effectiveQuoteCurrency,
		CapturedAt:          time.Now().Format(time.RFC3339),
		LeadID:              lead.ID,
		LeadCode:            lead.LeadCode,
		LeadName:            lead.Name,
		ProductID:           product.ID,
		ProductCode:         product.ProductCode,
		ProductName:         product.ProductName,
		ProductVersionID:    version.ID,
		VersionCode:         version.VersionCode,
		ReleaseID:           release.ID,
		ReleaseVersion:      release.ReleaseVersion,
		GitTag:              release.GitTag,
		CommitSHA:           release.CommitSHA,
		PriceTierID:         tier.ID,
		MOQ:                 tier.MOQ,
		TargetMarginPercent: tier.TargetMarginPercent,
		UnitCost:            tier.UnitCost,
		SalePrice:           salePrice,
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("生成成交快照失败: %w", err)
	}
	line.DealSnapshot = string(data)
	return nil
}

func parseDealSnapshot(raw string) *OrderLineDealSnapshot {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	item := new(OrderLineDealSnapshot)
	if err := json.Unmarshal([]byte(raw), item); err != nil {
		return nil
	}
	return item
}

func orderLineSourceLabel(deal *OrderLineDealSnapshot, line *odm_model.ProjectOrderLine) string {
	if deal != nil {
		tag := deal.GitTag
		if tag == "" {
			tag = deal.ReleaseVersion
		}
		return fmt.Sprintf("%s · %s · MOQ %d · %s %s", deal.LeadCode, tag, deal.MOQ, deal.SalePrice, deal.Currency)
	}
	if line != nil && line.ItemType == "goods" && line.ReleasePriceTierID == 0 {
		return "历史明细（未关联正式发布）"
	}
	return ""
}

// ListLeadOrderPriceSources returns priced formal releases of the lead's own product.
func ListLeadOrderPriceSources(ctx context.Context, doer *user_model.User, leadID int64) ([]*OrderPriceSource, error) {
	if leadID <= 0 {
		return nil, nil
	}
	lead, err := GetReadableLead(ctx, doer, leadID)
	if err != nil {
		return nil, err
	}
	if lead.ProductID <= 0 {
		return nil, nil
	}
	canRead, err := CanReadProductData(ctx, doer, lead.ProductID)
	if err != nil || !canRead {
		return nil, err
	}
	product, err := odm_model.GetProductByID(ctx, lead.ProductID)
	if err != nil {
		return nil, err
	}
	versions, err := odm_model.ListProductVersions(ctx, product.ID)
	if err != nil {
		return nil, err
	}
	var items []*OrderPriceSource
	for _, version := range versions {
		if version.BranchID <= 0 || strings.TrimSpace(version.BranchName) == "" {
			continue
		}
		releases, err := ListReadableProductReleases(ctx, doer, version.ID)
		if err != nil {
			return nil, err
		}
		for _, release := range releases {
			if release.ReleaseStatus != odm_model.ProductReleaseReleased || strings.TrimSpace(release.GitTag) == "" {
				continue
			}
			var tiers []*odm_model.ProductReleasePriceTier
			if err := db.GetEngine(ctx).Where("release_id = ?", release.ID).Asc("moq", "id").Find(&tiers); err != nil {
				return nil, err
			}
			for _, tier := range tiers {
				units, err := decimalToUnits(tier.SalePrice, 4)
				if err != nil || units <= 0 || (tier.Currency != "" && tier.Currency != effectiveQuoteCurrency) {
					continue
				}
				src := &OrderPriceSource{
					LeadID: lead.ID, ProductID: product.ID, ReleaseID: release.ID, PriceTierID: tier.ID,
					LeadCode: lead.LeadCode, LeadName: lead.Name, ProductCode: product.ProductCode, ProductName: product.ProductName,
					BranchName: version.BranchName, ReleaseVersion: release.ReleaseVersion, GitTag: release.GitTag,
					MOQ: tier.MOQ, TargetMarginPercent: tier.TargetMarginPercent, UnitCost: tier.UnitCost,
					SalePrice: tier.SalePrice, Currency: effectiveQuoteCurrency,
				}
				src.Value = goodsSourceValue(lead.ID, tier.ID)
				src.Label = fmt.Sprintf("%s · 方案 %s · 版本 %s · MOQ %d · %s %s",
					product.ProductName, version.BranchName, release.GitTag, tier.MOQ, tier.SalePrice, src.Currency)
				items = append(items, src)
			}
		}
	}
	return items, nil
}
