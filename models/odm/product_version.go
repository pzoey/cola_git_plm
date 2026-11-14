// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

type ProductVersion struct {
	ID int64 `xorm:"pk autoincr"`

	ProductID int64 `xorm:"NOT NULL INDEX"`

	BranchName string `xorm:"VARCHAR(255) NOT NULL"`
	BranchID   int64  `xorm:"NOT NULL"`

	VersionCode string `xorm:"VARCHAR(100) NOT NULL"`
	VersionName string `xorm:"VARCHAR(255)"`

	VersionStatus string `xorm:"VARCHAR(30) NOT NULL"`
	Description   string `xorm:"TEXT"`

	CreatedBy int64     `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	ProductName string `xorm:"-"`
}

func (ProductVersion) TableName() string {
	return "odm_product_version"
}

func init() {
	db.RegisterModel(new(ProductVersion))
}

// CreateProductVersion creates a product version.
func CreateProductVersion(
	ctx context.Context,
	version *ProductVersion,
) error {
	if version == nil {
		return fmt.Errorf("CreateProductVersion: version cannot be nil")
	}

	if version.ProductID <= 0 || version.BranchID <= 0 {
		return fmt.Errorf("CreateProductVersion: invalid product or branch ID")
	}

	_, err := db.GetEngine(ctx).Insert(version)
	if err != nil {
		return fmt.Errorf("CreateProductVersion: %w", err)
	}

	return nil
}
