// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/util"
)

type PackingRow struct {
	ID          int64
	TaskID      int64
	Code        string
	Kind        string
	Capacity    int
	ParentID    int64
	ParentCode  string
	PalletCode  string
	OuterCode   string
	InnerCode   string
	ProductCode string
	OrderNumber string
	ProductName string
	Batch       string
	ValidFrom   string
	ValidTo     string
	CreatedAt   time.Time
	PackedAt    time.Time
	Returned    bool
	ReturnedAt  time.Time
	Loaded      int64
	History     int64
}

// WithDisplayCodes makes a copy for text-only views such as XLSX exports.
func (row PackingRow) WithDisplayCodes() PackingRow {
	row.Code = util.PackingCodeDisplay(row.Code)
	row.ParentCode = util.PackingCodeDisplay(row.ParentCode)
	row.PalletCode = util.PackingCodeDisplay(row.PalletCode)
	row.OuterCode = util.PackingCodeDisplay(row.OuterCode)
	row.InnerCode = util.PackingCodeDisplay(row.InnerCode)
	row.ProductCode = util.PackingCodeDisplay(row.ProductCode)
	return row
}

func (row PackingRow) KindLabel() string { return PackingKindLabel(row.Kind) }

func (row PackingRow) Status() string {
	switch {
	case row.Returned:
		return "已退货"
	case row.Kind == PackingProduct:
		return "已装货"
	case row.Loaded >= int64(row.Capacity):
		return "已装满"
	default:
		return "未装满"
	}
}

const packingRowFields = `
	u.id, u.task_id, u.code, u.kind, u.capacity, u.parent_id, u.created_at, u.packed_at, u.returned, u.returned_at,
	COALESCE(p.code, '') AS parent_code,
	CASE WHEN u.kind = 'pallet' THEN u.code WHEN p.kind = 'pallet' THEN p.code
		WHEN g.kind = 'pallet' THEN g.code WHEN gp.kind = 'pallet' THEN gp.code ELSE '' END AS pallet_code,
	COALESCE(o.code, '') AS outer_code,
	CASE WHEN u.kind = 'inner' THEN u.code WHEN p.kind = 'inner' THEN p.code ELSE '' END AS inner_code,
	CASE WHEN u.kind = 'product' THEN u.code ELSE '' END AS product_code,
	COALESCE(t.order_number, o.order_number, '') AS order_number,
	COALESCE(t.product_name, '') AS product_name,
	COALESCE(t.batch, '') AS batch,
	COALESCE(t.valid_from, o.valid_from, '') AS valid_from,
	COALESCE(t.valid_to, o.valid_to, '') AS valid_to,
	(SELECT COUNT(1) FROM odm_packing_unit c WHERE c.parent_id = u.id AND c.returned = FALSE) AS loaded,
	(SELECT COUNT(1) FROM odm_packing_unit c WHERE c.parent_id = u.id) +
	(SELECT COUNT(1) FROM odm_packing_return r WHERE r.parent_id = u.id) AS history
`
const packingRowTables = `
	FROM (
		SELECT id, task_id, code, kind, capacity, parent_id, created_at, packed_at, returned, returned_at
		FROM odm_packing_unit
		UNION ALL
		SELECT id, task_id, code, 'product', 0, parent_id, created_at, packed_at, TRUE, returned_at
		FROM odm_packing_return
	) u
	LEFT JOIN odm_packing_task t ON t.id = u.task_id
	LEFT JOIN odm_packing_unit p ON p.id = u.parent_id
	LEFT JOIN odm_packing_unit g ON g.id = p.parent_id
	LEFT JOIN odm_packing_unit gp ON gp.id = g.parent_id
	LEFT JOIN odm_packing_unit o ON o.id = CASE
		WHEN u.kind = 'outer' THEN u.id
		WHEN p.kind = 'outer' THEN p.id
		WHEN g.kind = 'outer' THEN g.id
		ELSE 0 END
`

type PackingTaskSummary struct {
	Planned    int64
	Packed     int64
	Remaining  int64
	InnerBoxes int64
	OuterBoxes int64
	Pallets    int64
}

func GetPackingTaskSummary(ctx context.Context, task *odm_model.PackingTask) (PackingTaskSummary, error) {
	var summary PackingTaskSummary
	_, err := db.GetEngine(ctx).SQL(`
		SELECT COUNT(1) AS packed,
			COUNT(DISTINCT inner_box.id) AS inner_boxes,
			COUNT(DISTINCT outer_box.id) AS outer_boxes,
			COUNT(DISTINCT pallet.id) AS pallets
		FROM odm_packing_unit product
		JOIN odm_packing_unit inner_box ON inner_box.id = product.parent_id AND inner_box.kind = 'inner'
		LEFT JOIN odm_packing_unit outer_box ON outer_box.id = inner_box.parent_id AND outer_box.kind = 'outer'
		LEFT JOIN odm_packing_unit pallet ON pallet.id = outer_box.parent_id AND pallet.kind = 'pallet'
		WHERE product.task_id = ? AND product.kind = 'product' AND product.returned = FALSE`, task.ID).Get(&summary)
	summary.Planned = task.Quantity
	summary.Remaining = max(0, summary.Planned-summary.Packed)
	return summary, err
}

func PackingDetail(ctx context.Context, id int64) (*PackingRow, error) {
	row := new(PackingRow)
	found, err := db.GetEngine(ctx).SQL("SELECT "+packingRowFields+packingRowTables+" WHERE u.id = ?", id).Get(row)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, &PackingError{Message: "查无此编码", NotFound: true}
	}
	return row, nil
}

// PackingChildren returns the next level, including void product rows. These
// rows remain visible in traceability and are excluded from active counts.
func PackingChildren(ctx context.Context, id int64, page, size int) ([]PackingRow, error) {
	var rows []PackingRow
	err := db.GetEngine(ctx).SQL("SELECT "+packingRowFields+packingRowTables+
		" WHERE u.parent_id = ? ORDER BY u.packed_at DESC, u.id DESC LIMIT ? OFFSET ?",
		id, size, (page-1)*size).Find(&rows)
	return rows, err
}

func PackingOrderNumbers(ctx context.Context) ([]string, error) {
	var rows []struct{ OrderNumber string }
	err := db.GetEngine(ctx).SQL(`SELECT order_number FROM odm_packing_task
		UNION SELECT number AS order_number FROM odm_packing_order
		UNION SELECT order_number FROM odm_packing_unit WHERE order_number <> ''
		ORDER BY order_number`).Find(&rows)
	if err != nil {
		return nil, err
	}
	numbers := make([]string, 0, len(rows))
	for _, row := range rows {
		numbers = append(numbers, row.OrderNumber)
	}
	return numbers, nil
}

func ListPackingRows(ctx context.Context, orderNumber, keyword string, page, size int) ([]PackingRow, int64, error) {
	return listPackingRows(ctx, orderNumber, keyword, page, size, false)
}

func ListPackingExportRows(ctx context.Context, orderNumber, keyword string, limit int) ([]PackingRow, int64, error) {
	return listPackingRows(ctx, orderNumber, keyword, 1, limit, true)
}

func listPackingRows(ctx context.Context, orderNumber, keyword string, page, size int, forExport bool) ([]PackingRow, int64, error) {
	where := " WHERE 1 = 1"
	args := make([]any, 0, 8)
	if forExport {
		// A box or pallet belongs in the workbook only if its contents
		// include a product that is still packed.
		where += ` AND u.returned = FALSE AND (
			u.kind = 'product'
			OR (u.kind = 'inner' AND EXISTS (
				SELECT 1 FROM odm_packing_unit product
				WHERE product.parent_id = u.id AND product.kind = 'product' AND product.returned = FALSE))
			OR (u.kind = 'outer' AND EXISTS (
				SELECT 1 FROM odm_packing_unit inner_box
				JOIN odm_packing_unit product ON product.parent_id = inner_box.id
				WHERE inner_box.parent_id = u.id AND inner_box.kind = 'inner'
					AND product.kind = 'product' AND product.returned = FALSE))
			OR (u.kind = 'pallet' AND EXISTS (
				SELECT 1 FROM odm_packing_unit outer_box
				JOIN odm_packing_unit inner_box ON inner_box.parent_id = outer_box.id
				JOIN odm_packing_unit product ON product.parent_id = inner_box.id
				WHERE outer_box.parent_id = u.id AND outer_box.kind = 'outer' AND inner_box.kind = 'inner'
					AND product.kind = 'product' AND product.returned = FALSE))
		)`
	}
	if orderNumber = strings.TrimSpace(orderNumber); orderNumber != "" {
		where += ` AND (LOWER(COALESCE(t.order_number, o.order_number)) = LOWER(?)
			OR (u.task_id = 0 AND u.kind = 'pallet' AND EXISTS (
				SELECT 1 FROM odm_packing_unit outer_box
				WHERE outer_box.parent_id = u.id AND LOWER(outer_box.order_number) = LOWER(?))))`
		args = append(args, orderNumber, orderNumber)
	}
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		pattern := "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(keyword) + "%"
		if setting.Database.Type.IsMySQL() {
			// MySQL stores packing codes as bytes for exact uniqueness, but the
			// management search still uses case-insensitive text matching.
			where += ` AND (LOWER(CONVERT(u.code USING utf8mb4)) LIKE LOWER(?) ESCAPE '!'
				OR LOWER(CONVERT(p.code USING utf8mb4)) LIKE LOWER(?) ESCAPE '!'
				OR LOWER(CONVERT(g.code USING utf8mb4)) LIKE LOWER(?) ESCAPE '!'
				OR LOWER(CONVERT(gp.code USING utf8mb4)) LIKE LOWER(?) ESCAPE '!')`
		} else {
			where += ` AND (LOWER(u.code) LIKE LOWER(?) ESCAPE '!' OR LOWER(p.code) LIKE LOWER(?) ESCAPE '!'
				OR LOWER(g.code) LIKE LOWER(?) ESCAPE '!' OR LOWER(gp.code) LIKE LOWER(?) ESCAPE '!')`
		}
		args = append(args, pattern, pattern, pattern, pattern)
	}

	var count struct{ Total int64 }
	engine := db.GetEngine(ctx)
	if _, err := engine.SQL("SELECT COUNT(1) AS total"+packingRowTables+where, args...).Get(&count); err != nil {
		return nil, 0, err
	}
	if forExport && count.Total > int64(size) {
		return nil, count.Total, nil
	}
	page = max(1, min(page, int((count.Total+int64(size)-1)/int64(size))))
	args = append(args, size, (page-1)*size)
	var rows []PackingRow
	err := engine.SQL("SELECT "+packingRowFields+packingRowTables+where+" ORDER BY u.id DESC LIMIT ? OFFSET ?", args...).Find(&rows)
	return rows, count.Total, err
}
