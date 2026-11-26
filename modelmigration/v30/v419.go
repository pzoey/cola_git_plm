// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// brandV419 is the snapshot of odm_brand after the brand profile extension.
type brandV419 struct {
	ID int64 `xorm:"pk autoincr"`

	CustomerID  int64  `xorm:"NOT NULL DEFAULT 0 UNIQUE(customer_brand_name) INDEX"`
	BrandName   string `xorm:"VARCHAR(255) NOT NULL UNIQUE(customer_brand_name)"`
	Description string `xorm:"TEXT"`
	LogoURL     string `xorm:"VARCHAR(500)"`
	Positioning string `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`

	BrandCode   string `xorm:"VARCHAR(100) INDEX"`
	BrandNameEn string `xorm:"VARCHAR(255)"`
	Website     string `xorm:"VARCHAR(255)"`
	Country     string `xorm:"VARCHAR(100)"`

	BrandPositioning string `xorm:"VARCHAR(500) INDEX"`
	BrandLevel       string `xorm:"VARCHAR(50)"`
	BrandType        string `xorm:"VARCHAR(50)"`

	ProductCategories string `xorm:"VARCHAR(500)"`
	SalesChannels     string `xorm:"VARCHAR(500)"`
	TargetConsumers   string `xorm:"VARCHAR(500)"`
	TargetMarkets     string `xorm:"VARCHAR(500)"`

	Status string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled' INDEX"`

	IsApproved bool `xorm:"NOT NULL DEFAULT true"`

	CreatedBy int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (brandV419) TableName() string { return "odm_brand" }

// customerBrandV419 is the many-to-many relation between a customer and a brand.
// UNIQUE(customer_brand_relation) matches the model constraint: the same
// customer may not repeat the same relation type with the same brand.
type customerBrandV419 struct {
	ID int64 `xorm:"pk autoincr"`

	CustomerID int64 `xorm:"NOT NULL DEFAULT 0 UNIQUE(customer_brand_relation) INDEX"`
	BrandID    int64 `xorm:"NOT NULL DEFAULT 0 UNIQUE(customer_brand_relation) INDEX"`

	RelationType string `xorm:"VARCHAR(20) NOT NULL UNIQUE(customer_brand_relation)"`

	Region string `xorm:"VARCHAR(100)"`
	Remark string `xorm:"VARCHAR(500)"`

	Status string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled' INDEX"`

	CreatedBy int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (customerBrandV419) TableName() string { return "odm_customer_brand" }

// AddODMCustomerBrandRelation extends odm_brand and creates odm_customer_brand.
//
// Historical data: every brand with a positive customer_id becomes an "owner"
// relation of that customer, so existing opportunities keep their brand and the
// brand disappears from no customer view. brand.customer_id is kept untouched as
// the compatibility owner column. Brands whose customer_id is 0 or points to a
// deleted customer get no relation and are displayed as "归属待确认" on the brand
// page instead of being guessed; this migration never rewrites their owner.
func AddODMCustomerBrandRelation(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(brandV419),
		new(customerBrandV419),
	); err != nil {
		return fmt.Errorf("同步品牌档案字段与客户品牌关系表失败: %w", err)
	}

	backfill := `INSERT INTO odm_customer_brand
	(customer_id, brand_id, relation_type, region, remark, status, created_by, created_at, updated_at)
SELECT b.customer_id, b.id, 'owner', '', '', 'enabled', b.created_by, b.created_at, b.updated_at
FROM odm_brand b
INNER JOIN odm_customer c ON c.id = b.customer_id
WHERE b.customer_id > 0
  AND NOT EXISTS (
	SELECT 1 FROM odm_customer_brand cb
	WHERE cb.customer_id = b.customer_id
	  AND cb.brand_id = b.id
	  AND cb.relation_type = 'owner'
)`
	if _, err := x.Exec(backfill); err != nil {
		return fmt.Errorf("回填品牌归属客户关系失败: %w", err)
	}
	return nil
}
