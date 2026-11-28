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

// bindOrderLineSource applies T12 source rules. Goods lines must reference a
// readable lead of this opportunity, a released formal version of that lead's
// product, and one frozen price tier; the unit price is taken from the
// snapshot and cannot be entered by hand. Gift and sample lines do not need a
// price tier and keep the unit price from the form.
func bindOrderLineSource(ctx context.Context, doer *user_model.User, order *odm_model.ProjectOrder, line *odm_model.ProjectOrderLine, input OrderLineInput) error {
	leadID, tierID, err := parseGoodsSource(input.GoodsSource)
	if err != nil {
		return err
	}
	if line.ItemType != "goods" {
		line.LeadID, line.ReleaseID, line.ReleasePriceTierID, line.DealSnapshot = 0, 0, 0, ""
		return nil
	}
	if leadID <= 0 || tierID <= 0 {
		return fmt.Errorf("商品行必须选择本机会点线索下已正式发布的价格档")
	}
	if order.Currency != effectiveQuoteCurrency {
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
	release, err := GetProductReleaseByID(ctx, tier.ReleaseID)
	if err != nil {
		return err
	}
	if release.ReleaseStatus != odm_model.ProductReleaseReleased {
		return fmt.Errorf("只能引用已正式发布的版本，不能引用审批中或已拒绝的发布")
	}
	if release.CostSnapshot == "" || strings.TrimSpace(tier.SalePrice) == "" {
		return fmt.Errorf("该正式发布没有价格档快照，不能作为订单依据")
	}
	if tier.Currency != "" && tier.Currency != effectiveQuoteCurrency {
		return fmt.Errorf("价格档币种必须为 %s", effectiveQuoteCurrency)
	}
	version, err := odm_model.GetProductVersionByID(ctx, release.ProductVersionID)
	if err != nil {
		return err
	}
	if version.ProductID != lead.ProductID {
		return fmt.Errorf("所选价格档不属于该线索绑定的产品仓库")
	}
	product, err := odm_model.GetProductByID(ctx, version.ProductID)
	if err != nil {
		return err
	}
	units, err := decimalToUnits(tier.SalePrice, 4)
	if err != nil {
		return fmt.Errorf("发布售价无法写入订单单价：%w", err)
	}
	line.UnitPriceUnits, line.OriginalPriceUnits = units, units
	line.LeadID, line.ReleaseID, line.ReleasePriceTierID = lead.ID, release.ID, tier.ID
	if line.ProductCode == "" {
		line.ProductCode = product.ProductCode
	}
	if line.ProductName == "" {
		line.ProductName = product.ProductName
	}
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
		SalePrice:           tier.SalePrice,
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

// ListOrderPriceSources lists formal release price tiers that the caller may
// attach to a goods line of this opportunity: a readable lead of the
// opportunity, bound to a product, with at least one released version that
// has a frozen price-tier snapshot. Product-team membership is not required
// (AR places the order from the lead); finer permission is left to T14.
func ListOrderPriceSources(ctx context.Context, doer *user_model.User, projectID int64) ([]*OrderPriceSource, error) {
	items := make([]*OrderPriceSource, 0)
	if projectID <= 0 {
		return items, nil
	}
	leads := make([]*odm_model.Lead, 0)
	if err := db.GetEngine(ctx).Where("project_id = ?", projectID).Asc("id").Find(&leads); err != nil {
		return nil, err
	}
	for _, lead := range leads {
		ok, err := CanReadLead(ctx, doer, lead)
		if err != nil {
			return nil, err
		}
		if !ok || lead.ProductID <= 0 {
			continue
		}
		product, err := odm_model.GetProductByID(ctx, lead.ProductID)
		if err != nil {
			return nil, err
		}
		versions, err := odm_model.ListProductVersions(ctx, lead.ProductID)
		if err != nil {
			return nil, err
		}
		for _, version := range versions {
			releases, err := ListProductReleases(ctx, version.ID)
			if err != nil {
				return nil, err
			}
			released := make([]*odm_model.ProductRelease, 0)
			for _, release := range releases {
				if release.ReleaseStatus == odm_model.ProductReleaseReleased && release.CostSnapshot != "" {
					released = append(released, release)
				}
			}
			if err = FillReleaseCostSnapshots(ctx, released); err != nil {
				return nil, err
			}
			for _, release := range released {
				for _, tier := range release.PriceTiers {
					if strings.TrimSpace(tier.SalePrice) == "" {
						continue
					}
					src := &OrderPriceSource{
						LeadID:              lead.ID,
						ProductID:           product.ID,
						ReleaseID:           release.ID,
						PriceTierID:         tier.ID,
						LeadCode:            lead.LeadCode,
						LeadName:            lead.Name,
						ProductCode:         product.ProductCode,
						ProductName:         product.ProductName,
						ReleaseVersion:      release.ReleaseVersion,
						GitTag:              release.GitTag,
						MOQ:                 tier.MOQ,
						TargetMarginPercent: tier.TargetMarginPercent,
						UnitCost:            tier.UnitCost,
						SalePrice:           tier.SalePrice,
						Currency:            tier.Currency,
					}
					if src.Currency == "" {
						src.Currency = effectiveQuoteCurrency
					}
					src.Value = goodsSourceValue(lead.ID, tier.ID)
					src.Label = fmt.Sprintf("%s %s · %s %s · %s · MOQ %d · 售价 %s %s",
						lead.LeadCode, lead.Name, product.ProductCode, product.ProductName, release.GitTag, tier.MOQ, tier.SalePrice, src.Currency)
					items = append(items, src)
				}
			}
		}
	}
	return items, nil
}
