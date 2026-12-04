// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
	"gitea.dev/modules/util"

	"xorm.io/xorm"
)

type packingReturnV464 struct {
	ID            int64     `xorm:"pk"`
	Code          string    `xorm:"VARCHAR(512) NOT NULL"`
	CanonicalHash string    `xorm:"CHAR(64) NOT NULL INDEX"`
	TaskID        int64     `xorm:"NOT NULL INDEX"`
	ParentID      int64     `xorm:"NOT NULL INDEX"`
	CreatedAt     time.Time
	PackedAt      time.Time
	PackedBy      int64     `xorm:"NOT NULL DEFAULT 0"`
	ReturnedAt    time.Time
	ReturnedBy    int64     `xorm:"NOT NULL DEFAULT 0"`
}

func (packingReturnV464) TableName() string { return "odm_packing_return" }

type packingUniqueCodeV464 struct {
	CanonicalHash string `xorm:"CHAR(64) NOT NULL DEFAULT '' UNIQUE(packing_identity)"`
}

func (packingUniqueCodeV464) TableName() string { return "odm_packing_unit" }

func NormalizeODMPackingCodes(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(packingReturnV464)); err != nil {
		return err
	}
	var lastID int64
	for {
		var rows []packingProductCodeV463
		if err := x.Context(ctx).Cols("id", "code", "canonical_hash").Where("id > ?", lastID).
			Asc("id").Limit(1000).Find(&rows); err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		for _, row := range rows {
			if _, hash := util.PackingCodeKey(row.Code); row.CanonicalHash != hash {
				if _, err := x.Context(ctx).Exec("UPDATE odm_packing_unit SET canonical_hash = ? WHERE id = ?", hash, row.ID); err != nil {
					return err
				}
			}
			lastID = row.ID
		}
	}

	session := x.NewSession()
	defer session.Close()
	session.Context(ctx)
	if err := session.Begin(); err != nil {
		return err
	}
	defer session.Rollback()
	if _, err := session.Exec(`INSERT INTO odm_packing_return
		(id, code, canonical_hash, task_id, parent_id, created_at, packed_at, packed_by, returned_at, returned_by)
		SELECT u.id, u.code, u.canonical_hash, u.task_id, u.parent_id, u.created_at, u.packed_at, u.packed_by, u.returned_at, u.returned_by
		FROM odm_packing_unit u
		WHERE u.kind = 'product' AND u.returned = TRUE
			AND NOT EXISTS (SELECT 1 FROM odm_packing_return r WHERE r.id = u.id)`); err != nil {
		return err
	}
	if _, err := session.Exec(`DELETE FROM odm_packing_unit
		WHERE kind = 'product' AND returned = TRUE
			AND id IN (SELECT id FROM odm_packing_return)`); err != nil {
		return err
	}
	if err := session.Commit(); err != nil {
		return err
	}

	// Existing live conflicts require physical reconciliation. Never choose
	// between two boxes at startup. The scanner blocks such codes until fixed.
	var duplicate struct{ CanonicalHash string }
	found, err := x.Context(ctx).SQL(`SELECT canonical_hash FROM odm_packing_unit
		GROUP BY canonical_hash HAVING COUNT(*) > 1`).Get(&duplicate)
	if err != nil || found {
		return err
	}
	_, err = x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(packingUniqueCodeV464))
	return err
}
