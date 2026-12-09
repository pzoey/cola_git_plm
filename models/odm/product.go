// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"

	"xorm.io/builder"
)

type Product struct {
	ID int64 `xorm:"pk autoincr"`

	// An unbound repository is NULL in the database and zero in Go.
	RepoID int64 `xorm:"NULL UNIQUE"`

	ProductCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	ProductName string `xorm:"VARCHAR(255) NOT NULL"`
	CategoryID  int64  `xorm:"NOT NULL"`
	Description string `xorm:"TEXT"`

	ProductStatus string `xorm:"VARCHAR(30) NOT NULL"`

	CreatedBy int64     `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	SchemaVersion int    `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON       string `xorm:"TEXT"`

	CurrentReleaseID int64 `xorm:"INDEX NOT NULL DEFAULT 0"`

	// Source information for a product derived from a published release.
	SourceProductID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SourceReleaseID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SourceCommitSHA string `xorm:"VARCHAR(64)"`
	SourceGitTag    string `xorm:"VARCHAR(255)"`

	CategoryName string `xorm:"-"`
	RepoName     string `xorm:"-"`
	RepoLink     string `xorm:"-"`
}

// HasRepository reports whether the product has an engineering repository binding.
func (p *Product) HasRepository() bool {
	return p != nil && p.RepoID > 0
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

// GetProductByRepoID returns the product bound to a repository, or nil when the
// repository is not a product repository.
func GetProductByRepoID(ctx context.Context, repoID int64) (*Product, error) {
	if repoID <= 0 {
		return nil, nil
	}
	product := new(Product)
	has, err := db.GetEngine(ctx).Where("repo_id = ?", repoID).Get(product)
	if err != nil {
		return nil, fmt.Errorf("get ODM product by repo: %w", err)
	}
	if !has {
		return nil, nil
	}
	return product, nil
}

// IsProductRepository reports whether the repository is bound to an ODM product.
func IsProductRepository(ctx context.Context, repoID int64) (bool, error) {
	product, err := GetProductByRepoID(ctx, repoID)
	if err != nil {
		return false, err
	}
	return product != nil, nil
}

// readableProductCond limits products to those whose any product team includes the user.
func readableProductCond(userID int64) builder.Cond {
	return builder.In("id",
		builder.Select("odm_product_version.product_id").
			From("product_team").
			InnerJoin("product_team_member", "product_team_member.product_team_id = product_team.id").
			InnerJoin("odm_product_version", "odm_product_version.id = product_team.product_version_id").
			Where(builder.Eq{"product_team_member.user_id": userID}).
			GroupBy("odm_product_version.product_id"),
	)
}

// UserCanReadProduct reports whether the user belongs to any product team of the product.
func UserCanReadProduct(ctx context.Context, userID, productID int64) (bool, error) {
	if userID <= 0 || productID <= 0 {
		return false, nil
	}

	return db.GetEngine(ctx).
		Table("product_team").
		Join("INNER", "product_team_member", "product_team_member.product_team_id = product_team.id").
		Join("INNER", "odm_product_version", "odm_product_version.id = product_team.product_version_id").
		Where("odm_product_version.product_id = ? AND product_team_member.user_id = ?", productID, userID).
		Exist()
}

// UserCanReadProductVersion reports membership in the exact target version team.
func UserCanReadProductVersion(ctx context.Context, userID, versionID int64) (bool, error) {
	if userID <= 0 || versionID <= 0 {
		return false, nil
	}
	return db.GetEngine(ctx).
		Table("product_team_member").
		Join("INNER", "product_team", "product_team.id = product_team_member.product_team_id").
		Where("product_team.product_version_id = ? AND product_team_member.user_id = ?", versionID, userID).
		Exist()
}

// ListProducts returns filtered and paginated products visible to the user.
func ListProducts(
	ctx context.Context,
	userID int64,
	keyword string,
	page int,
	pageSize int,
	sortOrder string,
) ([]*Product, int64, error) {
	if userID <= 0 {
		return []*Product{}, 0, nil
	}
	return ListProductsScoped(ctx, readableProductCond(userID), keyword, page, pageSize, sortOrder)
}

// ListProductsScoped lists products with the caller's data permission
// condition. A nil scope means unrestricted.
func ListProductsScoped(
	ctx context.Context,
	scope builder.Cond,
	keyword string,
	page int,
	pageSize int,
	sortOrder string,
) ([]*Product, int64, error) {
	return ListProductsWithSpec(ctx, scope, keyword, ListSpec{}, page, pageSize, sortOrder)
}

// ListProductsWithSpec is ListProductsScoped with the column header filters
// and the single column sort of the product list; a column sort replaces
// sortOrder.
func ListProductsWithSpec(
	ctx context.Context,
	scope builder.Cond,
	keyword string,
	spec ListSpec,
	page int,
	pageSize int,
	sortOrder string,
) ([]*Product, int64, error) {
	if page <= 0 {
		page = 1
	}

	if pageSize <= 0 {
		pageSize = 20
	}

	countQuery := db.GetEngine(ctx).Table("odm_product")
	listQuery := db.GetEngine(ctx).Table("odm_product")
	if scope != nil {
		countQuery = countQuery.Where(scope)
		listQuery = listQuery.Where(scope)
	}

	if keyword = strings.TrimSpace(keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		condition := "(LOWER(product_name) LIKE ? OR LOWER(product_code) LIKE ?)"

		countQuery = countQuery.Where(condition, like, like)
		listQuery = listQuery.Where(condition, like, like)
	}

	total, err := spec.Where(countQuery).Count(new(Product))
	if err != nil {
		return nil, 0, fmt.Errorf("count ODM products: %w", err)
	}

	listQuery = spec.Where(listQuery)
	switch {
	case spec.SortCol != "":
		listQuery = spec.Order(listQuery, "id")
	case sortOrder == "newest":
		listQuery = listQuery.Desc("created_at")
	case sortOrder == "alphabetically":
		listQuery = listQuery.Asc("product_name").Asc("id")
	default:
		listQuery = listQuery.Desc("updated_at")
	}

	products := make([]*Product, 0)

	err = listQuery.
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

	if product.RepoID < 0 {
		return fmt.Errorf("CreateProduct: invalid repository ID")
	}

	// Keep the numeric accessor for existing callers, but never persist zero.
	// Several products may be unbound; the unique index still protects real IDs.
	_, err := db.GetEngine(ctx).Context(ctx).Nullable("repo_id").Insert(product)
	if err != nil {
		return fmt.Errorf("CreateProduct: %w", err)
	}

	return nil
}

// UpdateProduct updates a product's main information.
func UpdateProduct(ctx context.Context, product *Product) error {
	if product == nil || product.ID <= 0 {
		return fmt.Errorf("UpdateProduct: invalid product")
	}
	affected, err := db.GetEngine(ctx).
		ID(product.ID).
		Cols("product_name", "category_id", "description", "product_status", "schema_version", "ext_json").
		Update(product)
	if err != nil {
		return fmt.Errorf("UpdateProduct: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("产品不存在")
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

// CountReadableProducts counts products visible to the user, optionally filtered by status.
func CountReadableProducts(ctx context.Context, userID int64, status string) (int64, error) {
	if userID <= 0 {
		return 0, nil
	}
	return CountProductsScoped(ctx, readableProductCond(userID), status)
}

// CountProductsScoped counts products inside the caller's data permission
// scope, optionally filtered by status.
func CountProductsScoped(ctx context.Context, scope builder.Cond, status string) (int64, error) {
	sess := db.GetEngine(ctx).Table("odm_product")
	if scope != nil {
		sess = sess.Where(scope)
	}
	if status = strings.TrimSpace(status); status != "" {
		sess = sess.Where("product_status = ?", status)
	}
	total, err := sess.Count(new(Product))
	if err != nil {
		return 0, fmt.Errorf("count readable ODM products: %w", err)
	}
	return total, nil
}
