// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"strings"
	"time"

	"gitea.dev/models/db"
)

type PackingRow struct {
	ID          int64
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
	ValidFrom   string
	ValidTo     string
	CreatedAt   time.Time
	PackedAt    time.Time
	Returned    bool
	ReturnedAt  time.Time
	Loaded      int64
	History     int64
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
	u.id, u.code, u.kind, u.capacity, u.parent_id, u.created_at, u.packed_at, u.returned, u.returned_at,
	COALESCE(p.code, '') AS parent_code,
	CASE WHEN u.kind = 'pallet' THEN u.code WHEN p.kind = 'pallet' THEN p.code
		WHEN g.kind = 'pallet' THEN g.code WHEN gp.kind = 'pallet' THEN gp.code ELSE '' END AS pallet_code,
	COALESCE(o.code, '') AS outer_code,
	CASE WHEN u.kind = 'inner' THEN u.code WHEN p.kind = 'inner' THEN p.code ELSE '' END AS inner_code,
	CASE WHEN u.kind = 'product' THEN u.code ELSE '' END AS product_code,
	COALESCE(o.order_number, '') AS order_number,
	COALESCE(o.valid_from, '') AS valid_from,
	COALESCE(o.valid_to, '') AS valid_to,
	(SELECT COUNT(1) FROM odm_packing_unit c WHERE c.parent_id = u.id AND c.returned = FALSE) AS loaded,
	(SELECT COUNT(1) FROM odm_packing_unit c WHERE c.parent_id = u.id) AS history
`
const packingRowTables = `
	FROM odm_packing_unit u
	LEFT JOIN odm_packing_unit p ON p.id = u.parent_id
	LEFT JOIN odm_packing_unit g ON g.id = p.parent_id
	LEFT JOIN odm_packing_unit gp ON gp.id = g.parent_id
	LEFT JOIN odm_packing_unit o ON o.id = CASE
		WHEN u.kind = 'outer' THEN u.id
		WHEN p.kind = 'outer' THEN p.id
		WHEN g.kind = 'outer' THEN g.id
		ELSE 0 END
`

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

func ListPackingRows(ctx context.Context, orderID int64, keyword string, page, size int) ([]PackingRow, int64, error) {
	where := " WHERE 1 = 1"
	args := make([]any, 0, 8)
	if orderID > 0 {
		where += ` AND (o.order_id = ? OR (u.kind = 'pallet' AND EXISTS (
			SELECT 1 FROM odm_packing_unit outer_box
			WHERE outer_box.parent_id = u.id AND outer_box.order_id = ?)))`
		args = append(args, orderID, orderID)
	}
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		where += ` AND (INSTR(LOWER(u.code), LOWER(?)) > 0 OR INSTR(LOWER(p.code), LOWER(?)) > 0
			OR INSTR(LOWER(g.code), LOWER(?)) > 0 OR INSTR(LOWER(gp.code), LOWER(?)) > 0)`
		args = append(args, keyword, keyword, keyword, keyword)
	}

	var count struct{ Total int64 }
	engine := db.GetEngine(ctx)
	if _, err := engine.SQL("SELECT COUNT(1) AS total"+packingRowTables+where, args...).Get(&count); err != nil {
		return nil, 0, err
	}
	page = max(1, min(page, int((count.Total+int64(size)-1)/int64(size))))
	args = append(args, size, (page-1)*size)
	var rows []PackingRow
	err := engine.SQL("SELECT "+packingRowFields+packingRowTables+where+" ORDER BY u.id DESC LIMIT ? OFFSET ?", args...).Find(&rows)
	return rows, count.Total, err
}
