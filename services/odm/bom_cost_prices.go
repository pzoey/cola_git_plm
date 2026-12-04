// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"time"

	odm_model "gitea.dev/models/odm"
)

// GetWorkspaceBOMCost values the visible BOM including staged additions and
// updates, but excluding staged deletions. It also annotates the editor rows.
func GetWorkspaceBOMCost(ctx context.Context, rows []BOMLineView) (*ProductVersionCost, error) {
	lines := make([]*BOMCostLine, 0, len(rows))
	for i := range rows {
		row := &rows[i]
		if row.PendingOperation == odm_model.BOMOperationDelete {
			continue
		}
		row.Cost = &BOMCostLine{
			BOMID: row.BOMID, MaterialID: row.MaterialID, Quantity: row.Quantity, Unit: row.Unit,
			EstimatedUnitPrice: row.EstimatedUnitPrice,
		}
		lines = append(lines, row.Cost)
	}
	result, _, err := priceBOMCostLines(ctx, lines)
	return result, err
}

func priceBOMCostLines(ctx context.Context, lines []*BOMCostLine) (*ProductVersionCost, *big.Rat, error) {
	ids := make([]int64, 0, len(lines))
	for _, line := range lines {
		ids = append(ids, line.MaterialID)
	}
	completed, quotes, open, err := materialEffectivePrices(ctx, ids)
	if err != nil {
		return nil, nil, err
	}
	today := time.Now().Format(time.DateOnly)
	result := &ProductVersionCost{Lines: lines}
	total := new(big.Rat)
	for _, line := range lines {
		if o := open[line.MaterialID]; o != nil {
			line.OpenInquiryID, line.OpenInquiryCode = o.ID, o.InquiryCode
		}
		inquiry := completed[line.MaterialID]
		var quote *odm_model.MaterialInquirySupplier
		if inquiry != nil {
			quote = quotes[inquiry.EffectiveQuoteID]
		}
		quantity, qok := new(big.Rat).SetString(strings.TrimSpace(line.Quantity))
		lineCost := resolveBOMLineCost(line, quantity, qok, inquiry, quote, today)
		if lineCost == nil {
			result.Blocking = append(result.Blocking, line)
			continue
		}
		line.LineCost = formatCostRat(lineCost)
		total.Add(total, lineCost)
		result.HasEstimates = result.HasEstimates || line.PriceSource == "estimate"
	}
	result.Complete = len(lines) > 0 && len(result.Blocking) == 0
	if result.Complete {
		result.TotalCost = formatCostRat(total)
	}
	return result, total, nil
}

func resolveBOMLineCost(line *BOMCostLine, quantity *big.Rat, qok bool, inquiry *odm_model.MaterialInquiry, quote *odm_model.MaterialInquirySupplier, today string) *big.Rat {
	if quote != nil {
		line.InquiryID, line.InquiryCode, line.QuoteID = inquiry.ID, inquiry.InquiryCode, quote.ID
		line.SupplierName, line.QuoteDate, line.ValidUntil = quote.SupplierName, quote.QuoteDate, quote.ValidUntil
		line.ActualUnitPrice, line.ActualPriceUnit, line.ActualCurrency = quote.Price, quote.PriceUnit, quote.Currency
	}
	if !qok || quantity.Sign() <= 0 {
		line.Problem = "BOM 用量无效"
		return nil
	}
	if quote == nil {
		line.ActualProblem = "未询价，没有有效单价"
		if line.OpenInquiryID > 0 {
			line.ActualProblem = "询价中，尚无已完成询价的有效单价"
		}
	} else {
		price, ok := new(big.Rat).SetString(strings.TrimSpace(quote.Price))
		pricedQuantity, compatible := quantityInPriceUnit(quantity, line.Unit, quote.PriceUnit)
		switch {
		case quote.Currency != effectiveQuoteCurrency:
			line.ActualProblem = "实际报价币种不是 " + effectiveQuoteCurrency
		case !ok || price.Sign() <= 0:
			line.ActualProblem = "实际报价无效"
		case quote.ValidUntil != "" && quote.ValidUntil < today:
			line.ActualProblem = "实际报价已过有效期（" + quote.ValidUntil + "）"
		case strings.TrimSpace(quote.PriceUnit) == "":
			line.ActualProblem = "实际报价缺少计价单位，请录入带计价单位的报价修订"
		case !compatible:
			line.ActualProblem = fmt.Sprintf("BOM 单位 %s 与报价计价单位 %s 无法换算", line.Unit, quote.PriceUnit)
		default:
			line.UnitPrice, line.PriceUnit, line.PriceSource = formatCostRat(price), quote.PriceUnit, "actual"
			return new(big.Rat).Mul(pricedQuantity, price)
		}
	}
	estimate, ok := new(big.Rat).SetString(strings.TrimSpace(line.EstimatedUnitPrice))
	if ok && estimate.Sign() > 0 {
		line.UnitPrice, line.PriceUnit, line.PriceSource = formatCostRat(estimate), line.Unit, "estimate"
		return new(big.Rat).Mul(quantity, estimate)
	}
	line.Problem = line.ActualProblem + "，且未填写预估单价"
	return nil
}
