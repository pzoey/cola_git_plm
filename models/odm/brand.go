// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"

	"xorm.io/builder"
)

const (
	BrandStatusEnabled  = "enabled"
	BrandStatusDisabled = "disabled"
)

// Brand is an independent commercial brand subject. CustomerID stays as the
// compatibility ownership field (the customer that owns the record), while
// odm_customer_brand carries every business relation, so one brand can be
// operated by several customers and one customer can hold several brands.
type Brand struct {
	ID int64 `xorm:"pk autoincr"`

	CustomerID  int64  `xorm:"NOT NULL DEFAULT 0 UNIQUE(customer_brand_name) INDEX"`
	BrandName   string `xorm:"VARCHAR(255) NOT NULL UNIQUE(customer_brand_name)"`
	Description string `xorm:"TEXT"`
	LogoURL     string `xorm:"VARCHAR(500)"`
	// Positioning preserves the legacy commercial positioning field.
	Positioning string `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`

	// BrandCode is the business number of the brand. It is unique when set; the
	// service rejects duplicates because legacy rows may still be empty.
	BrandCode   string `xorm:"VARCHAR(100) INDEX"`
	BrandNameEn string `xorm:"VARCHAR(255)"`
	Website     string `xorm:"VARCHAR(255)"`
	Country     string `xorm:"VARCHAR(100)"`

	// BrandPositioning / BrandLevel / BrandType hold odm_dict_item item keys.
	BrandPositioning string `xorm:"VARCHAR(50) INDEX"`
	BrandLevel       string `xorm:"VARCHAR(50)"`
	BrandType        string `xorm:"VARCHAR(50)"`

	// ProductCategories, TargetConsumers, TargetMarkets and SalesChannels are
	// dictionary key lists serialized as "|key1|key2|" (see NormalizeMultiValue).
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

func (Brand) TableName() string {
	return "odm_brand"
}

func init() {
	db.RegisterModel(new(Brand))
}

func IsValidBrandStatus(status string) bool {
	return status == BrandStatusEnabled || status == BrandStatusDisabled
}

type BrandListOptions struct {
	Keyword string
	// CustomerID filters brands that have an enabled relation with the customer.
	// The legacy Brand.CustomerID is still honoured so older rows stay visible.
	CustomerID int64
	Status     string
	BrandType  string
	BrandLevel string
	Page       int
	PageSize   int
	// Scope is the unified data permission condition built by
	// services/odm.DataScopeCond.
	Scope builder.Cond
}

func ListBrands(ctx context.Context, opts BrandListOptions) ([]*Brand, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}

	countQuery := db.GetEngine(ctx).Table("odm_brand")
	listQuery := db.GetEngine(ctx).Table("odm_brand")

	if keyword := strings.TrimSpace(opts.Keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		condition := "(LOWER(brand_name) LIKE ? OR LOWER(brand_name_en) LIKE ? OR LOWER(brand_code) LIKE ? OR LOWER(description) LIKE ?)"
		countQuery = countQuery.Where(condition, like, like, like, like)
		listQuery = listQuery.Where(condition, like, like, like, like)
	}
	if opts.CustomerID > 0 {
		// A brand belongs to a customer through an enabled relation; the legacy
		// owner column is kept as a fallback for rows not yet migrated.
		relationCond := func() builder.Cond {
			sub := builder.Select("brand_id").
				From("odm_customer_brand").
				Where(builder.Eq{
					"customer_id": opts.CustomerID,
					"status":      CustomerBrandStatusEnabled,
				})
			return builder.Or(
				builder.Expr("customer_id = ?", opts.CustomerID),
				builder.In("id", sub),
			)
		}
		countQuery = countQuery.And(relationCond())
		listQuery = listQuery.And(relationCond())
	}
	if opts.Status != "" {
		countQuery = countQuery.And("status = ?", opts.Status)
		listQuery = listQuery.And("status = ?", opts.Status)
	}
	for _, filter := range []struct{ column, value string }{
		{"brand_type", opts.BrandType}, {"brand_level", opts.BrandLevel},
	} {
		if value := strings.TrimSpace(filter.value); value != "" {
			countQuery = countQuery.And(filter.column+" = ?", value)
			listQuery = listQuery.And(filter.column+" = ?", value)
		}
	}
	if opts.Scope != nil {
		countQuery = countQuery.Where(opts.Scope)
		listQuery = listQuery.Where(opts.Scope)
	}

	total, err := countQuery.Count(new(Brand))
	if err != nil {
		return nil, 0, fmt.Errorf("ListBrands: count: %w", err)
	}

	brands := make([]*Brand, 0)
	if err := listQuery.
		OrderBy("brand_name ASC, id ASC").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).
		Find(&brands); err != nil {
		return nil, 0, fmt.Errorf("ListBrands: query: %w", err)
	}
	return brands, total, nil
}

// ListBrandsByCustomer returns every brand connected to a customer through a
// relation, plus legacy owned brands, disabled brands included so historical
// associations stay visible.
func ListBrandsByCustomer(ctx context.Context, customerID int64) ([]*Brand, error) {
	brands := make([]*Brand, 0)
	if customerID <= 0 {
		return brands, nil
	}
	sub := builder.Select("brand_id").
		From("odm_customer_brand").
		Where(builder.Eq{"customer_id": customerID})
	if err := db.GetEngine(ctx).
		Where(builder.Or(
			builder.Expr("customer_id = ?", customerID),
			builder.In("id", sub),
		)).
		OrderBy("brand_name ASC").
		Find(&brands); err != nil {
		return nil, fmt.Errorf("ListBrandsByCustomer: %w", err)
	}
	return brands, nil
}

// ListSelectableBrands returns every enabled brand; the opportunity form filters
// them by the customer's enabled relations (ListActiveBrandCustomerIDs).
func ListSelectableBrands(ctx context.Context) ([]*Brand, error) {
	brands := make([]*Brand, 0)
	if err := db.GetEngine(ctx).
		Where("status = ?", BrandStatusEnabled).
		OrderBy("brand_name ASC").
		Find(&brands); err != nil {
		return nil, fmt.Errorf("ListSelectableBrands: %w", err)
	}
	return brands, nil
}

func GetBrandByID(ctx context.Context, id int64) (*Brand, error) {
	if id <= 0 {
		return nil, fmt.Errorf("品牌ID不正确")
	}
	brand := new(Brand)
	has, err := db.GetEngine(ctx).ID(id).Get(brand)
	if err != nil {
		return nil, fmt.Errorf("GetBrandByID: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("品牌不存在")
	}
	return brand, nil
}

// ErrBrandNameDuplicated reports the database unique index on
// (customer_id, brand_name), including concurrent inserts that pass the
// pre-check.
var ErrBrandNameDuplicated = errors.New("该客户下已存在同名品牌")

func isDuplicatedBrandNameError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "duplicate") || strings.Contains(msg, "unique constraint") || strings.Contains(msg, "unique failed")
}

func CreateBrand(ctx context.Context, brand *Brand) error {
	if brand == nil {
		return fmt.Errorf("品牌信息不能为空")
	}
	if _, err := db.GetEngine(ctx).Insert(brand); err != nil {
		if isDuplicatedBrandNameError(err) {
			return ErrBrandNameDuplicated
		}
		return fmt.Errorf("创建品牌失败: %w", err)
	}
	return nil
}

func UpdateBrand(ctx context.Context, brand *Brand) error {
	if brand == nil || brand.ID <= 0 {
		return fmt.Errorf("品牌信息不正确")
	}
	_, err := db.GetEngine(ctx).
		ID(brand.ID).
		Cols(
			"customer_id",
			"brand_name",
			"brand_code",
			"brand_name_en",
			"logo_url",
			"positioning",
			"website",
			"country",
			"brand_positioning",
			"brand_level",
			"brand_type",
			"product_categories",
			"target_consumers",
			"target_markets",
			"sales_channels",
			"description",
			"status",
		).
		Update(brand)
	if err != nil {
		if isDuplicatedBrandNameError(err) {
			return ErrBrandNameDuplicated
		}
		return fmt.Errorf("更新品牌失败: %w", err)
	}
	return nil
}

func UpdateBrandStatus(ctx context.Context, id int64, status string) error {
	if id <= 0 || !IsValidBrandStatus(status) {
		return fmt.Errorf("品牌状态不正确")
	}
	if _, err := db.GetEngine(ctx).ID(id).Cols("status").Update(&Brand{Status: status}); err != nil {
		return fmt.Errorf("更新品牌状态失败: %w", err)
	}
	return nil
}

func DeleteBrand(ctx context.Context, id int64) error {
	affected, err := db.GetEngine(ctx).ID(id).Delete(new(Brand))
	if err != nil {
		return fmt.Errorf("删除品牌失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("品牌不存在")
	}
	return nil
}

// BrandNameExists checks the customer-scoped uniqueness rule. Different
// customers may reuse the same brand name.
func BrandNameExists(ctx context.Context, customerID int64, name string, excludeID int64) (bool, error) {
	name = strings.TrimSpace(name)
	if customerID <= 0 || name == "" {
		return false, nil
	}
	session := db.GetEngine(ctx).
		Where("customer_id = ?", customerID).
		And("LOWER(brand_name) = ?", strings.ToLower(name))
	if excludeID > 0 {
		session = session.And("id <> ?", excludeID)
	}
	count, err := session.Count(new(Brand))
	if err != nil {
		return false, fmt.Errorf("检查品牌名称失败: %w", err)
	}
	return count > 0, nil
}

func CountBrandsByCustomer(ctx context.Context, customerID int64) (int64, error) {
	if customerID <= 0 {
		return 0, nil
	}
	count, err := db.GetEngine(ctx).Where("customer_id = ?", customerID).Count(new(Brand))
	if err != nil {
		return 0, fmt.Errorf("统计客户品牌失败: %w", err)
	}
	return count, nil
}

// BrandCustomerNames resolves the customer name of each brand in one query so
// list pages do not run a lookup per row.
func BrandCustomerNames(ctx context.Context, brands []*Brand) (map[int64]string, error) {
	names := make(map[int64]string, len(brands))
	ids := make([]int64, 0, len(brands))
	seen := make(map[int64]bool, len(brands))
	for _, brand := range brands {
		if brand == nil || brand.CustomerID <= 0 || seen[brand.CustomerID] {
			continue
		}
		seen[brand.CustomerID] = true
		ids = append(ids, brand.CustomerID)
	}
	if len(ids) == 0 {
		return names, nil
	}
	customers := make([]*Customer, 0, len(ids))
	if err := db.GetEngine(ctx).In("id", ids).Find(&customers); err != nil {
		return nil, fmt.Errorf("查询品牌所属客户失败: %w", err)
	}
	for _, customer := range customers {
		names[customer.ID] = customer.CustomerName
	}
	return names, nil
}

// ListBrandProducts returns the products of the opportunities that reference
// the brand. Products are owned by projects, so a brand reaches them through
// odm_project_product rather than a direct column.
func ListBrandProducts(ctx context.Context, brandID int64, limit int) ([]*Product, int64, error) {
	if brandID <= 0 {
		return nil, 0, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	productIDs := builder.Select("product_id").
		From("odm_project_product").
		Where(builder.In("project_id", builder.Select("id").From("odm_project").Where(builder.Eq{"brand_id": brandID})))
	products := make([]*Product, 0, limit)
	if err := db.GetEngine(ctx).In("id", productIDs).Asc("id").Limit(limit).Find(&products); err != nil {
		return nil, 0, fmt.Errorf("查询品牌关联产品失败: %w", err)
	}
	count, err := db.GetEngine(ctx).In("id", productIDs).Count(new(Product))
	if err != nil {
		return nil, 0, fmt.Errorf("统计品牌关联产品失败: %w", err)
	}
	return products, count, nil
}

func CountProjectsByBrand(ctx context.Context, brandID int64) (int64, error) {
	if brandID <= 0 {
		return 0, nil
	}
	count, err := db.GetEngine(ctx).Where("brand_id = ?", brandID).Count(new(Project))
	if err != nil {
		return 0, fmt.Errorf("统计品牌关联机会点失败: %w", err)
	}
	return count, nil
}
