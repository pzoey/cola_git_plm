// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"math/big"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

const materialStockQueryBatch = 400
const noMaterialStock = "暂无库存记录"

type materialStockTotal struct {
	MaterialID  int64
	StorageUnit string
	Quantity    string
}

// FormatStockQuantity trims decimal storage padding, preserving zero and negative
// balances. Keep on-hand precision independent of float64 in display code.
func FormatStockQuantity(value string) string {
	q, ok := new(big.Rat).SetString(strings.TrimSpace(value))
	if !ok {
		return value
	}
	return strings.TrimRight(strings.TrimRight(q.FloatString(6), "0"), ".")
}

// ListMaterialStockSummaries checks material data scope before querying stock.
// It sums only equal storage units, never adding boxes, pieces, kilograms, etc.
func ListMaterialStockSummaries(ctx context.Context, doer *user_model.User, ids []int64) (map[int64]string, error) {
	result := make(map[int64]string)
	if len(ids) == 0 || doer == nil {
		return result, nil
	}
	scope, err := DataScopeCond(ctx, doer, "material")
	if err != nil {
		return nil, err
	}
	choices, err := loadDictionaryChoices(ctx, []string{quantityUnitDictionary})
	if err != nil {
		return nil, err
	}
	labels := quantityUnitLabels(choices[quantityUnitDictionary])
	unique := make(map[int64]bool, len(ids))
	var clean []int64
	for _, id := range ids {
		if id > 0 && !unique[id] {
			clean = append(clean, id)
			unique[id] = true
		}
	}
	for start := 0; start < len(clean); start += materialStockQueryBatch {
		batch := clean[start:min(start+materialStockQueryBatch, len(clean))]
		query := db.GetEngine(ctx).In("id", batch)
		if !doer.IsAdmin {
			query = query.Where("status = ?", "enabled")
		}
		if scope != nil {
			query = query.Where(scope)
		}
		var allowed []*odm_model.Material
		if err := query.Cols("id").Find(&allowed); err != nil {
			return nil, err
		}
		if len(allowed) == 0 {
			continue
		}
		readable := make([]int64, 0, len(allowed))
		for _, m := range allowed {
			readable = append(readable, m.ID)
			result[m.ID] = noMaterialStock
		}
		var totals []materialStockTotal
		if err := db.GetEngine(ctx).Table("odm_material_stock").
			Select("material_id, storage_unit, SUM(quantity) AS quantity").
			In("material_id", readable).GroupBy("material_id, storage_unit").
			Asc("material_id", "storage_unit").Find(&totals); err != nil {
			return nil, err
		}
		parts := make(map[int64][]string)
		for _, total := range totals {
			unit := labels[quantityUnitKey(total.StorageUnit)]
			if unit == "" {
				unit = total.StorageUnit
			}
			parts[total.MaterialID] = append(parts[total.MaterialID], FormatStockQuantity(total.Quantity)+" "+unit)
		}
		for id, quantities := range parts {
			result[id] = strings.Join(quantities, " / ")
		}
	}
	return result, nil
}

func AttachMaterialStockSummaries(ctx context.Context, doer *user_model.User, materials []*odm_model.Material) error {
	ids := make([]int64, 0, len(materials))
	for _, material := range materials {
		ids = append(ids, material.ID)
	}
	summaries, err := ListMaterialStockSummaries(ctx, doer, ids)
	if err != nil {
		return err
	}
	for _, material := range materials {
		material.StockSummary = summaries[material.ID]
	}
	return nil
}

// CountMaterialStock and ListMaterialStockPage are called only after the
// material detail handler verifies the caller's material access.
func CountMaterialStock(ctx context.Context, materialID int64) (int64, error) {
	return db.GetEngine(ctx).Where("material_id = ?", materialID).Count(new(odm_model.MaterialStock))
}

func ListMaterialStockPage(ctx context.Context, materialID int64, page, pageSize int) ([]*odm_model.MaterialStock, error) {
	rows := make([]*odm_model.MaterialStock, 0)
	err := db.GetEngine(ctx).Where("material_id = ?", materialID).
		Asc("warehouse_code", "location_code", "lot_no", "storage_unit", "id").
		Limit(pageSize, (page-1)*pageSize).Find(&rows)
	for _, row := range rows {
		row.Quantity = FormatStockQuantity(row.Quantity)
	}
	return rows, err
}
