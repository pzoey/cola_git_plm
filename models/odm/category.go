package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
)

const (
	CategoryTypeProduct  = "product"
	CategoryTypeMaterial = "material"
)

type Category struct {
	ID           int64  `xorm:"pk autoincr"`
	Name         string `xorm:"VARCHAR(255) NOT NULL"`
	Code         string `xorm:"VARCHAR(100) UNIQUE NOT NULL"`
	CategoryType string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'product'"`
	Description  string `xorm:"TEXT"`
	Status       string `xorm:"VARCHAR(20) NOT NULL"`

	MaterialOwnerID                   int64 `xorm:"INDEX NOT NULL DEFAULT 0"`
	MaterialActiveSchemaVersion       int   `xorm:"NOT NULL DEFAULT 0"`
	ProductActiveSchemaVersion        int   `xorm:"NOT NULL DEFAULT 0"`
	ProductVersionActiveSchemaVersion int   `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	AttributeCount          int64  `xorm:"-"`
	ProductCount            int64  `xorm:"-"`
	MaterialCount           int64  `xorm:"-"`
	MaterialOwnerConfigured bool   `xorm:"-"`
	MaterialOwnerName       string `xorm:"-"`
}

func (Category) TableName() string {
	return "odm_category"
}

func init() {
	db.RegisterModel(new(Category))
}

type CategoryListOptions struct {
	Keyword      string
	Status       string
	CategoryType string
	Page         int
	PageSize     int
	// ListSpec carries the column header filters and sort.
	ListSpec
}

func ListCategories(ctx context.Context, opts CategoryListOptions) ([]*Category, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}

	countQuery := db.GetEngine(ctx).Table("odm_category")
	listQuery := db.GetEngine(ctx).Table("odm_category")

	if keyword := strings.TrimSpace(opts.Keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		condition := "(LOWER(name) LIKE ? OR LOWER(code) LIKE ?)"
		countQuery = countQuery.Where(condition, like, like)
		listQuery = listQuery.Where(condition, like, like)
	}

	if opts.Status != "" {
		countQuery = countQuery.And("status = ?", opts.Status)
		listQuery = listQuery.And("status = ?", opts.Status)
	}

	if opts.CategoryType != "" {
		countQuery = countQuery.And("category_type = ?", opts.CategoryType)
		listQuery = listQuery.And("category_type = ?", opts.CategoryType)
	}

	total, err := opts.ListSpec.Where(countQuery).Count(new(Category))
	if err != nil {
		return nil, 0, fmt.Errorf("ListCategories: count: %w", err)
	}

	categories := make([]*Category, 0)
	err = opts.ListSpec.OrderBy(opts.ListSpec.Where(listQuery), "id ASC", "id").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).
		Find(&categories)
	if err != nil {
		return nil, 0, fmt.Errorf("ListCategories: query: %w", err)
	}

	return categories, total, nil
}

func GetCategoryByID(ctx context.Context, id int64) (*Category, error) {
	if id <= 0 {
		return nil, fmt.Errorf("GetCategoryByID: invalid category ID")
	}

	category := new(Category)
	has, err := db.GetEngine(ctx).ID(id).Get(category)
	if err != nil {
		return nil, fmt.Errorf("GetCategoryByID: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("GetCategoryByID: category %d not found", id)
	}

	return category, nil
}

func GetCategoryByCode(ctx context.Context, code string) (*Category, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, fmt.Errorf("GetCategoryByCode: empty category code")
	}

	category := new(Category)
	has, err := db.GetEngine(ctx).Where("code = ?", code).Get(category)
	if err != nil {
		return nil, fmt.Errorf("GetCategoryByCode: %w", err)
	}
	if !has {
		return nil, nil
	}
	return category, nil
}

func ListAllCategories(ctx context.Context) ([]*Category, error) {
	categories := make([]*Category, 0)
	err := db.GetEngine(ctx).Table("odm_category").Asc("id").Find(&categories)
	if err != nil {
		return nil, fmt.Errorf("ListAllCategories: %w", err)
	}
	return categories, nil
}

func CreateCategory(ctx context.Context, category *Category) error {
	if category == nil {
		return fmt.Errorf("CreateCategory: category cannot be nil")
	}

	_, err := db.GetEngine(ctx).Insert(category)
	if err != nil {
		return fmt.Errorf("CreateCategory: %w", err)
	}
	return nil
}

func UpdateCategory(ctx context.Context, category *Category) error {
	if category == nil || category.ID <= 0 {
		return fmt.Errorf("UpdateCategory: invalid category")
	}

	affected, err := db.GetEngine(ctx).
		ID(category.ID).
		Cols("name", "code", "category_type", "description", "status", "material_owner_id").
		Update(category)
	if err != nil {
		return fmt.Errorf("UpdateCategory: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("UpdateCategory: category %d not found", category.ID)
	}
	return nil
}

func UpdateCategoryStatus(ctx context.Context, id int64, status string) error {
	if id <= 0 {
		return fmt.Errorf("UpdateCategoryStatus: invalid category ID")
	}
	if status != "enabled" && status != "disabled" {
		return fmt.Errorf("UpdateCategoryStatus: invalid status")
	}

	affected, err := db.GetEngine(ctx).
		ID(id).
		Cols("status").
		Update(&Category{Status: status})
	if err != nil {
		return fmt.Errorf("UpdateCategoryStatus: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("UpdateCategoryStatus: category %d not found", id)
	}
	return nil
}

func CountCategoriesByStatus(ctx context.Context, status string) (int64, error) {
	return db.GetEngine(ctx).
		Where("status = ?", status).
		Count(new(Category))
}
