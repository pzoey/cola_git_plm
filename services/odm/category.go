package odm

import (
	"context"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

type CategoryInput struct {
	Name         string
	Code         string
	CategoryType string
	Description  string
	Status       string
}

// ListCategories returns categories with related counts.
func ListCategories(
	ctx context.Context,
	opts odm_model.CategoryListOptions,
) ([]*odm_model.Category, int64, error) {
	categories, total, err := odm_model.ListCategories(ctx, opts)
	if err != nil {
		return nil, 0, err
	}

	engine := db.GetEngine(ctx)

	hasAttributeTable, err := engine.IsTableExist("odm_category_attribute")
	if err != nil {
		return nil, 0, fmt.Errorf("ListCategories: check attribute table: %w", err)
	}

	hasProductTable, err := engine.IsTableExist("odm_product")
	if err != nil {
		return nil, 0, fmt.Errorf("ListCategories: check product table: %w", err)
	}

	hasMaterialTable, err := engine.IsTableExist("odm_material")
	if err != nil {
		return nil, 0, fmt.Errorf("ListCategories: check material table: %w", err)
	}

	for _, category := range categories {
		if hasAttributeTable {
			category.AttributeCount, err = db.GetEngine(ctx).
				Table("odm_category_attribute").
				Where("category_id = ?", category.ID).
				Count()
			if err != nil {
				return nil, 0, fmt.Errorf("ListCategories: count attributes: %w", err)
			}
		}

		if hasProductTable {
			category.ProductCount, err = db.GetEngine(ctx).
				Table("odm_product").
				Where("category_id = ?", category.ID).
				Count()
			if err != nil {
				return nil, 0, fmt.Errorf("ListCategories: count products: %w", err)
			}
		}
		if hasMaterialTable {
			category.MaterialCount, err = db.GetEngine(ctx).
				Table("odm_material").
				Where("category_id = ?", category.ID).
				Count()
			if err != nil {
				return nil, 0, fmt.Errorf("ListCategories: count materials: %w", err)
			}
		}
	}

	return categories, total, nil
}

// GetCategory returns one category.
func GetCategory(ctx context.Context, id int64) (*odm_model.Category, error) {
	return odm_model.GetCategoryByID(ctx, id)
}

// CreateCategory validates and creates a category.
func CreateCategory(ctx context.Context, input CategoryInput) error {
	input.normalize()

	if err := input.Validate(); err != nil {
		return err
	}

	exists, err := categoryCodeExists(ctx, input.Code, 0)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("分类编码已经存在")
	}

	return odm_model.CreateCategory(ctx, &odm_model.Category{
		Name:         input.Name,
		Code:         input.Code,
		CategoryType: input.CategoryType,
		Description:  input.Description,
		Status:       input.Status,
	})
}

// UpdateCategory validates and updates a category.
func UpdateCategory(ctx context.Context, id int64, input CategoryInput) error {
	category, err := odm_model.GetCategoryByID(ctx, id)
	if err != nil {
		return err
	}

	input.normalize()
	if err := input.Validate(); err != nil {
		return err
	}

	exists, err := categoryCodeExists(ctx, input.Code, id)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("分类编码已经存在")
	}

	category.Name = input.Name
	category.Code = input.Code
	category.Description = input.Description
	category.Status = input.Status
	category.CategoryType = input.CategoryType

	return odm_model.UpdateCategory(ctx, category)
}

// SetCategoryStatus enables or disables a category.
func SetCategoryStatus(ctx context.Context, id int64, status string) error {
	if status != "enabled" && status != "disabled" {
		return fmt.Errorf("分类状态不正确")
	}
	return odm_model.UpdateCategoryStatus(ctx, id, status)
}

// CountCategories returns the number of categories in a status.
func CountCategories(ctx context.Context, status string) (int64, error) {
	return odm_model.CountCategoriesByStatus(ctx, status)
}

func categoryCodeExists(ctx context.Context, code string, excludeID int64) (bool, error) {
	query := db.GetEngine(ctx).Where("code = ?", code)

	if excludeID > 0 {
		query = query.And("id != ?", excludeID)
	}

	return query.Exist(new(odm_model.Category))
}

func (input *CategoryInput) normalize() {
	input.Name = strings.TrimSpace(input.Name)
	input.Code = strings.TrimSpace(input.Code)
	input.Description = strings.TrimSpace(input.Description)
	input.Status = strings.TrimSpace(input.Status)
	input.CategoryType = strings.TrimSpace(input.CategoryType)
	if input.CategoryType == "" {
		input.CategoryType = odm_model.CategoryTypeProduct
	}

	if input.Status == "" {
		input.Status = "enabled"
	}
}

func (input CategoryInput) Validate() error {
	if input.Name == "" {
		return fmt.Errorf("分类名称不能为空")
	}
	if input.Code == "" {
		return fmt.Errorf("分类编码不能为空")
	}
	if input.Status != "enabled" && input.Status != "disabled" {
		return fmt.Errorf("分类状态不正确")
	}
	if input.CategoryType != odm_model.CategoryTypeProduct &&
		input.CategoryType != odm_model.CategoryTypeMaterial {
		return fmt.Errorf("分类类型不正确")
	}
	return nil
}
