// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/models/db"
)

// MaterialStock is a manually maintained on-hand balance, read-only in ColaFlow.
type MaterialStock struct {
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

func (MaterialStock) TableName() string { return "odm_material_stock" }

func init() { db.RegisterModel(new(MaterialStock)) }
