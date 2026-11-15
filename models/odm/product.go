// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
)

type Product struct {
	ID int64 `xorm:"pk autoincr"`

	RepoID int64 `xorm:"NOT NULL UNIQUE"`

	ProductCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	ProductName string `xorm:"VARCHAR(255) NOT NULL"`
	CategoryID  int64  `xorm:"NOT NULL"`
	Description string `xorm:"TEXT"`

	ProductStatus string `xorm:"VARCHAR(30) NOT NULL"`

	CreatedBy int64     `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	// Source information for a product derived from a published release.
	SourceProductID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SourceReleaseID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SourceCommitSHA string `xorm:"VARCHAR(64)"`
	SourceGitTag    string `xorm:"VARCHAR(255)"`

	CategoryName string `xorm:"-"`
	RepoName     string `xorm:"-"`
	RepoLink     string `xorm:"-"`
}

func (Product) TableName() string {
	return "odm_product"
}

func init() {
	db.RegisterModel(new(Product))
}

// GetProductByID returns a product by ID.
func GetProductByID(ctx context.Context, id int64) (*Product, error) {
	if id <= 0 {
		return nil, fmt.Errorf("invalid ODM product ID")
	}

	product := new(Product)

	has, err := db.GetEngine(ctx).ID(id).Get(product)
	if err != nil {
		return nil, fmt.Errorf("get ODM product: %w", err)
	}

	if !has {
		return nil, fmt.Errorf("ODM product %d not found", id)
	}

	return product, nil
}

// ListProducts returns filtered and paginated products.
func ListProducts(
	ctx context.Context,
	keyword string,
	page int,
	pageSize int,
) ([]*Product, int64, error) {
	if page <= 0 {
		page = 1
	}

	if pageSize <= 0 {
		pageSize = 20
	}

	countQuery := db.GetEngine(ctx).Table("odm_product")
	listQuery := db.GetEngine(ctx).Table("odm_product")

	if keyword = strings.TrimSpace(keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		condition := "(LOWER(product_name) LIKE ? OR LOWER(product_code) LIKE ?)"

		countQuery = countQuery.Where(condition, like, like)
		listQuery = listQuery.Where(condition, like, like)
	}

	total, err := countQuery.Count(new(Product))
	if err != nil {
		return nil, 0, fmt.Errorf("count ODM products: %w", err)
	}

	products := make([]*Product, 0)

	err = listQuery.
		Desc("updated_at").
		Limit(pageSize, (page-1)*pageSize).
		Find(&products)
	if err != nil {
		return nil, 0, fmt.Errorf("list ODM products: %w", err)
	}

	return products, total, nil
}

// CreateProduct creates an ODM product.
func CreateProduct(ctx context.Context, product *Product) error {
	if product == nil {
		return fmt.Errorf("CreateProduct: product cannot be nil")
	}

	if product.RepoID <= 0 {
		return fmt.Errorf("CreateProduct: invalid repository ID")
	}

	_, err := db.GetEngine(ctx).Insert(product)
	if err != nil {
		return fmt.Errorf("CreateProduct: %w", err)
	}

	return nil
}

// ListDerivedProducts returns products derived from the given source product.
func ListDerivedProducts(
	ctx context.Context,
	sourceProductID int64,
) ([]*Product, error) {
	if sourceProductID <= 0 {
		return nil, fmt.Errorf("invalid source product ID")
	}

	products := make([]*Product, 0)

	err := db.GetEngine(ctx).
		Where("source_product_id = ?", sourceProductID).
		Desc("created_at").
		Desc("id").
		Limit(20).
		Find(&products)
	if err != nil {
		return nil, fmt.Errorf("list derived products: %w", err)
	}

	return products, nil
}
