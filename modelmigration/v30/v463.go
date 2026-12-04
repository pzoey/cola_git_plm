// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"

	"gitea.dev/modelmigration/base"
	"gitea.dev/modules/util"

	"xorm.io/xorm"
)

type packingProductCodeV463 struct {
	ID            int64  `xorm:"pk autoincr"`
	Code          string `xorm:"VARCHAR(512) NOT NULL"`
	CanonicalHash string `xorm:"CHAR(64) NOT NULL DEFAULT '' INDEX"`
}

func (packingProductCodeV463) TableName() string { return "odm_packing_unit" }

func IndexODMPackingProductCodes(ctx context.Context, x base.EngineMigration) error {
	// Do not enforce a new unique index or drop records: historical conflicts
	// must remain visible for the operator to reconcile against physical boxes.
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(packingProductCodeV463)); err != nil {
		return err
	}
	var lastID int64
	for {
		var rows []packingProductCodeV463
		if err := x.Context(ctx).Cols("id", "code").Where("kind = ? AND id > ?", "product", lastID).
			Asc("id").Limit(1000).Find(&rows); err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		for _, row := range rows {
			if normalized, hash := util.PackingProductCodeKey(row.Code); normalized != row.Code && hash != "" {
				if _, err := x.Context(ctx).Exec("UPDATE odm_packing_unit SET canonical_hash = ? WHERE id = ?", hash, row.ID); err != nil {
					return err
				}
			}
			lastID = row.ID
		}
	}
}
