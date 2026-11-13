package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
	"gitea.dev/modules/log"
)

// CategoryAttribute represents the attribute configuration
// associated with a product category.
type CategoryAttribute struct {
	ID          int64 `xorm:"pk autoincr"`
	CategoryID  int64 `xorm:"NOT NULL unique(udx_category_attribute)"`
	AttributeID int64 `xorm:"NOT NULL unique(udx_category_attribute)"`

	ValueScope string `xorm:"VARCHAR(20) NOT NULL"`
	Required   bool   `xorm:"NOT NULL"`
	Visible    bool   `xorm:"NOT NULL"`
	Editable   bool   `xorm:"NOT NULL"`
	SortOrder  int    `xorm:"NOT NULL"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (CategoryAttribute) TableName() string {
	return "odm_category_attribute"
}

func init() {
	db.RegisterModel(new(CategoryAttribute))
}

// ListCategoryAttributes returns all attribute configurations
// associated with a product category.
func ListCategoryAttributes(ctx context.Context, categoryID int64) ([]*CategoryAttribute, error) {
	if categoryID <= 0 {
		return nil, fmt.Errorf("invalid ODM category ID")
	}

	configurations := make([]*CategoryAttribute, 0)

	err := db.GetEngine(ctx).
		Where("category_id = ?", categoryID).
		Asc("sort_order").
		Asc("id").
		Find(&configurations)
	if err != nil {
		return nil, fmt.Errorf("list ODM category attributes: %w", err)
	}

	return configurations, nil
}

// GetCategoryAttributeByID returns a category attribute configuration.
func GetCategoryAttributeByID(ctx context.Context, id int64) (*CategoryAttribute, error) {
	if id <= 0 {
		return nil, fmt.Errorf("invalid ODM category attribute ID")
	}

	configuration := new(CategoryAttribute)

	has, err := db.GetEngine(ctx).ID(id).Get(configuration)
	if err != nil {
		return nil, fmt.Errorf("get ODM category attribute: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("ODM category attribute %d not found", id)
	}

	return configuration, nil
}

// CreateCategoryAttribute creates a category attribute configuration.
func CreateCategoryAttribute(ctx context.Context, configuration *CategoryAttribute) error {
	if configuration == nil {
		return fmt.Errorf("category attribute cannot be nil")
	}

	if configuration.CategoryID <= 0 || configuration.AttributeID <= 0 {
		return fmt.Errorf("invalid category or attribute ID")
	}

	affected, err := db.GetEngine(ctx).Insert(configuration)

	log.Info(
		"ODM category attribute insert: affected=%d, err=%v, data=%+v",
		affected,
		err,
		configuration,
	)

	if err != nil {
		return fmt.Errorf("create ODM category attribute: %w", err)
	}

	if affected == 0 {
		return fmt.Errorf("create ODM category attribute: no row inserted")
	}

	return nil
}

// UpdateCategoryAttribute updates an existing category attribute configuration.
func UpdateCategoryAttribute(ctx context.Context, configuration *CategoryAttribute) error {
	if configuration == nil || configuration.ID <= 0 {
		return fmt.Errorf("invalid ODM category attribute")
	}

	affected, err := db.GetEngine(ctx).
		ID(configuration.ID).
		Cols(
			"value_scope",
			"required",
			"visible",
			"editable",
			"sort_order",
		).
		Update(configuration)
	if err != nil {
		return fmt.Errorf("update ODM category attribute: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("ODM category attribute %d not found", configuration.ID)
	}

	return nil
}

// DeleteCategoryAttribute removes a category attribute configuration.
func DeleteCategoryAttribute(ctx context.Context, categoryID, id int64) error {
	if categoryID <= 0 || id <= 0 {
		return fmt.Errorf("invalid category attribute identifiers")
	}

	affected, err := db.GetEngine(ctx).
		Where("category_id = ?", categoryID).
		ID(id).
		Delete(new(CategoryAttribute))
	if err != nil {
		return fmt.Errorf("delete ODM category attribute: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("ODM category attribute %d not found", id)
	}

	return nil
}
