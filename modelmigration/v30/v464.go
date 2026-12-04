// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"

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

func NormalizeODMPackingCodes(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(packingReturnV464)); err != nil {
		return err
	}
	// Raw-code identity does not need the old hash backfill or hash index.
	// Only archive returned products; preserve every live record and code.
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
	return session.Commit()
}
