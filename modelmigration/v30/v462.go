// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type materialStockV462 struct {
	ID            int64     `xorm:"pk autoincr"`
	MaterialID    int64     `xorm:"NOT NULL UNIQUE(material_stock_key)"`
	WarehouseCode string    `xorm:"VARCHAR(64) NOT NULL UNIQUE(material_stock_key)"`
	WarehouseName string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	LocationCode  string    `xorm:"VARCHAR(64) NOT NULL DEFAULT '' UNIQUE(material_stock_key)"`
	LocationName  string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	LotNo         string    `xorm:"VARCHAR(80) NOT NULL DEFAULT '' UNIQUE(material_stock_key)"`
	StorageUnit   string    `xorm:"VARCHAR(30) NOT NULL UNIQUE(material_stock_key)"`
	Quantity      string    `xorm:"DECIMAL(24,6) NOT NULL"`
	UpdatedAt     time.Time `xorm:"DATETIME NOT NULL"`
}

func (materialStockV462) TableName() string { return "odm_material_stock" }

func AddODMMaterialStock(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(materialStockV462))
	return err
}
