// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type packingUnitV457 struct {
	CodeHash  string `xorm:"CHAR(64) NOT NULL unique(code_return)"`
	ReturnKey int64  `xorm:"NOT NULL DEFAULT 0 unique(code_return)"`
}

func (packingUnitV457) TableName() string { return "odm_packing_unit" }

func AllowODMPackingProductReuse(ctx context.Context, x base.EngineMigration) error {
	// Replace the unique code_hash index with (code_hash, return_key).
	// Live rows share key 0; returned rows keep the hash and use their own IDs.
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(packingUnitV457)); err != nil {
		return err
	}
	_, err := x.Context(ctx).Exec("UPDATE odm_packing_unit SET return_key = id WHERE returned = TRUE AND return_key = 0")
	return err
}
