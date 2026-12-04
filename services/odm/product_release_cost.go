// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

// releaseCostFormula describes how the frozen amounts were calculated.
const releaseCostFormula = "单件成本 = Σ(换算到报价计价单位的正式 BOM 用量 × 物料有效单价，取自已完成询价单选定报价)；售价 = 单件成本 ÷ (1 − 目标毛利率)；CNY，显示与存储保留 6 位小数"

// buildReleaseCost is the formal release cost gate (T11). It refuses when the
// BOM is empty, any BOM material lacks a usable effective unit price (and lists
// those materials), or the version has no valid MOQ price tier. Otherwise it
// returns the unit cost, the cost snapshot JSON and the price tiers to freeze
// (ReleaseID still 0). Callers hold the version coordination lock.
func buildReleaseCost(ctx context.Context, versionID int64) (string, string, []*odm_model.ProductReleasePriceTier, error) {
	cost, err := calculateVersionCost(ctx, versionID)
	if err != nil {
		return "", "", nil, err
	}
	if len(cost.Lines) == 0 {
		return "", "", nil, fmt.Errorf("当前版本正式 BOM 为空，无法计算成本，不能发布")
	}
	names := make([]string, 0)
	for _, line := range cost.Lines {
		reason := line.Problem
		if line.PriceSource == "estimate" {
			reason = "当前使用预估价：" + line.ActualProblem
		}
		if reason != "" {
			names = append(names, fmt.Sprintf("%s（%s）", costLineMaterialLabel(line), reason))
		}
	}
	if len(names) > 0 {
		return "", "", nil, fmt.Errorf("以下物料缺少可用的实际询价，不能正式发布：%s", strings.Join(names, "；"))
	}
	if len(cost.Tiers) == 0 {
		return "", "", nil, fmt.Errorf("请先在「成本与价格档」中设置至少一个 MOQ 价格档，再发布")
	}
	tiers := make([]*odm_model.ProductReleasePriceTier, 0, len(cost.Tiers))
	for _, tier := range cost.Tiers {
		if tier.SalePrice == "" || tier.UnitCost == "" {
			return "", "", nil, fmt.Errorf("MOQ %d 的价格档无法计算售价，请检查目标毛利率", tier.MOQ)
		}
		tiers = append(tiers, &odm_model.ProductReleasePriceTier{
			MOQ:                 tier.MOQ,
			TargetMarginPercent: tier.TargetMarginPercent,
			UnitCost:            tier.UnitCost,
			SalePrice:           tier.SalePrice,
			Currency:            effectiveQuoteCurrency,
		})
	}
	snapshot := &odm_model.ReleaseCostSnapshot{
		Currency:   effectiveQuoteCurrency,
		Formula:    releaseCostFormula,
		CapturedAt: time.Now().Format(time.RFC3339),
		UnitCost:   cost.TotalCost,
		Lines:      make([]*odm_model.ReleaseCostLine, 0, len(cost.Lines)),
	}
	for _, line := range cost.Lines {
		snapshot.Lines = append(snapshot.Lines, &odm_model.ReleaseCostLine{
			BOMID:        line.BOMID,
			MaterialID:   line.MaterialID,
			MaterialCode: line.MaterialCode,
			MaterialName: line.MaterialName,
			Quantity:     line.Quantity,
			Unit:         line.Unit,
			UnitPrice:    line.UnitPrice,
			PriceUnit:    line.PriceUnit,
			LineCost:     line.LineCost,
			InquiryID:    line.InquiryID,
			InquiryCode:  line.InquiryCode,
			QuoteID:      line.QuoteID,
			SupplierName: line.SupplierName,
			QuoteDate:    line.QuoteDate,
			ValidUntil:   line.ValidUntil,
		})
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return "", "", nil, fmt.Errorf("生成成本快照失败: %w", err)
	}
	return cost.TotalCost, string(data), tiers, nil
}

func costLineMaterialLabel(line *BOMCostLine) string {
	switch {
	case line.MaterialName != "" && line.MaterialCode != "":
		return line.MaterialName + " " + line.MaterialCode
	case line.MaterialName != "":
		return line.MaterialName
	case line.MaterialCode != "":
		return line.MaterialCode
	default:
		return fmt.Sprintf("物料 #%d", line.MaterialID)
	}
}

// FillReleaseCostSnapshots loads the frozen price tiers and cost lines of
// releases for display. Releases created before T11 have neither.
func FillReleaseCostSnapshots(ctx context.Context, releases []*odm_model.ProductRelease) error {
	if len(releases) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(releases))
	byID := make(map[int64]*odm_model.ProductRelease, len(releases))
	for _, release := range releases {
		ids = append(ids, release.ID)
		byID[release.ID] = release
		release.PriceTiers = make([]*odm_model.ProductReleasePriceTier, 0)
		if release.CostSnapshot != "" {
			snapshot := new(odm_model.ReleaseCostSnapshot)
			if err := json.Unmarshal([]byte(release.CostSnapshot), snapshot); err != nil {
				return fmt.Errorf("读取发布成本快照失败: %w", err)
			}
			release.CostLines = snapshot.Lines
		}
	}
	tiers := make([]*odm_model.ProductReleasePriceTier, 0)
	if err := db.GetEngine(ctx).In("release_id", ids).Asc("release_id", "moq").Find(&tiers); err != nil {
		return err
	}
	for _, tier := range tiers {
		if release := byID[tier.ReleaseID]; release != nil {
			release.PriceTiers = append(release.PriceTiers, tier)
		}
	}
	return nil
}
