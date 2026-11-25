// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// brandV402 creates the customer-scoped brand library table.
type brandV402 struct {
	ID          int64     `xorm:"pk autoincr"`
	CustomerID  int64     `xorm:"NOT NULL DEFAULT 0 UNIQUE(customer_brand_name) INDEX"`
	BrandName   string    `xorm:"VARCHAR(255) NOT NULL UNIQUE(customer_brand_name)"`
	Description string    `xorm:"TEXT"`
	LogoURL     string    `xorm:"VARCHAR(500)"`
	Status      string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled' INDEX"`
	CreatedBy   int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (brandV402) TableName() string { return "odm_brand" }

// projectBrandV402 adds the optional brand association to opportunities.
type projectBrandV402 struct {
	ID      int64 `xorm:"pk autoincr"`
	BrandID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
}

func (projectBrandV402) TableName() string { return "odm_project" }

// AddODMBrandLibrary introduces the brand library owned by customers and the
// optional brand reference on opportunities. Historical rows keep brand_id = 0,
// so existing customer / opportunity data stays valid.
func AddODMBrandLibrary(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(brandV402),
		new(projectBrandV402),
	); err != nil {
		return fmt.Errorf("同步品牌库及机会点品牌字段失败: %w", err)
	}
	return nil
}
