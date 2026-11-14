// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

func AddODMMaterialManagement(_ context.Context, x base.EngineMigration) error {
	type Category struct {
		ID           int64  `xorm:"pk autoincr"`
		Name         string `xorm:"VARCHAR(255) NOT NULL"`
		Code         string `xorm:"VARCHAR(100) UNIQUE NOT NULL"`
		CategoryType string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'product'"`
		Description  string `xorm:"TEXT"`
		Status       string `xorm:"VARCHAR(20) NOT NULL"`
	}

	type AttributeValue struct {
		ID               int64  `xorm:"pk autoincr"`
		ProductID        int64  `xorm:"NOT NULL DEFAULT 0"`
		ProductVersionID int64  `xorm:"NOT NULL DEFAULT 0"`
		MaterialID       int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
		AttributeID      int64  `xorm:"NOT NULL INDEX"`
		ValueJSON        string `xorm:"TEXT"`
	}

	type Material struct {
		ID int64 `xorm:"pk autoincr"`

		MaterialCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
		MaterialName string `xorm:"VARCHAR(255) NOT NULL"`
		CategoryID   int64  `xorm:"NOT NULL INDEX"`

		Specification string `xorm:"VARCHAR(500)"`
		Unit          string `xorm:"VARCHAR(30) NOT NULL"`

		SupplierID           int64  `xorm:"NOT NULL INDEX"`
		SupplierMaterialCode string `xorm:"VARCHAR(100)"`
		Brand                string `xorm:"VARCHAR(255)"`

		ShelfLifeDays    int     `xorm:"NOT NULL DEFAULT 0"`
		PurchasePrice    float64 `xorm:"DECIMAL(18,6) NOT NULL DEFAULT 0"`
		Currency         string  `xorm:"VARCHAR(10) NOT NULL DEFAULT 'CNY'"`
		MinPurchaseQty   float64 `xorm:"DECIMAL(18,6) NOT NULL DEFAULT 0"`
		StorageCondition string  `xorm:"VARCHAR(500)"`

		Status string `xorm:"VARCHAR(20) NOT NULL"`
		Remark string `xorm:"TEXT"`
	}

	_, err := x.SyncWithOptions(
		xorm.SyncOptions{IgnoreDropIndices: true},
		new(Category),
		new(AttributeValue),
		new(Material),
	)
	return err
}
