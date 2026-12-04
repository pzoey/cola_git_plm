// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"strings"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type packingRawUnitV465 struct {
	Code string `xorm:"VARCHAR(512) NOT NULL INDEX(raw_code)"`
}

func (packingRawUnitV465) TableName() string { return "odm_packing_unit" }

type packingRawReturnV465 struct {
	Code string `xorm:"VARCHAR(512) NOT NULL INDEX(raw_code)"`
}

func (packingRawReturnV465) TableName() string { return "odm_packing_return" }

func UseODMRawPackingCodes(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(packingRawUnitV465), new(packingRawReturnV465)); err != nil {
		return err
	}

	// The previous hash indexes must not block inserts after a manual edit of
	// code. Keep the historical values and all packing/return rows intact.
	const table = "odm_packing_unit"
	indexes, err := x.Dialect().GetIndexes(x.DB(), ctx, table)
	if err != nil {
		return err
	}
	for _, index := range indexes {
		var obsolete bool
		for _, column := range index.Cols {
			if strings.EqualFold(column, "code_hash") || strings.EqualFold(column, "canonical_hash") {
				obsolete = true
				break
			}
		}
		if obsolete {
			if _, err := x.Context(ctx).Exec(x.Dialect().DropIndexSQL(table, index)); err != nil {
				return err
			}
		}
	}
	return nil
}
