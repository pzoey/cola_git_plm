// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type materialQuoteUnitV459 struct {
	PriceUnit string `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
}

func (materialQuoteUnitV459) TableName() string { return "odm_material_inquiry_supplier" }

func AddODMMaterialQuoteUnit(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(materialQuoteUnitV459))
	return err
}
