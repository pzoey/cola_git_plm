// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

// CategoryAttributeConfig is the category attribute data displayed by templates.
type CategoryAttributeConfig struct {
	ID            int64
	CategoryID    int64
	AttributeID   int64
	AttributeName string
	AttributeCode string
	DataType      string
	ValueScope    string
	Required      bool
	Visible       bool
	Editable      bool
	SortOrder     int
}

// CategoryAttributeInput represents one submitted category attribute configuration.
type CategoryAttributeInput struct {
	AttributeID int64
	ValueScope  string
	Required    bool
	Visible     bool
	Editable    bool
	SortOrder   int
}

// ListCategoryAttributeConfigs returns configured attributes for a category.
func ListCategoryAttributeConfigs(
	ctx context.Context,
	categoryID int64,
) ([]CategoryAttributeConfig, error) {
	if categoryID <= 0 {
		return nil, fmt.Errorf("ListCategoryAttributeConfigs: invalid category ID")
	}

	configurations, err := odm_model.ListCategoryAttributes(ctx, categoryID)
	if err != nil {
		return nil, fmt.Errorf("ListCategoryAttributeConfigs: %w", err)
	}

	result := make([]CategoryAttributeConfig, 0, len(configurations))

	for _, configuration := range configurations {
		attribute, err := odm_model.GetAttributeByID(ctx, configuration.AttributeID)
		if err != nil {
			return nil, fmt.Errorf("ListCategoryAttributeConfigs: %w", err)
		}

		result = append(result, CategoryAttributeConfig{
			ID:            configuration.ID,
			CategoryID:    configuration.CategoryID,
			AttributeID:   configuration.AttributeID,
			AttributeName: attribute.AttributeName,
			AttributeCode: attribute.AttributeCode,
			DataType:      attribute.DataType,
			ValueScope:    configuration.ValueScope,
			Required:      configuration.Required,
			Visible:       configuration.Visible,
			Editable:      configuration.Editable,
			SortOrder:     configuration.SortOrder,
		})
	}

	return result, nil
}

// ListAvailableCategoryAttributes returns enabled attributes
// that have not yet been configured for the category.
func ListAvailableCategoryAttributes(
	ctx context.Context,
	categoryID int64,
) ([]*odm_model.Attribute, error) {
	if categoryID <= 0 {
		return nil, fmt.Errorf("ListAvailableCategoryAttributes: invalid category ID")
	}

	configurations, err := odm_model.ListCategoryAttributes(ctx, categoryID)
	if err != nil {
		return nil, fmt.Errorf("ListAvailableCategoryAttributes: %w", err)
	}

	configuredIDs := make(map[int64]bool, len(configurations))
	for _, configuration := range configurations {
		configuredIDs[configuration.AttributeID] = true
	}

	attributes, _, err := odm_model.ListAttributes(ctx, odm_model.AttributeListOptions{
		Status:   "enabled",
		Page:     1,
		PageSize: 10000,
	})
	if err != nil {
		return nil, fmt.Errorf("ListAvailableCategoryAttributes: %w", err)
	}

	result := make([]*odm_model.Attribute, 0, len(attributes))

	for _, attribute := range attributes {
		if !configuredIDs[attribute.ID] {
			result = append(result, attribute)
		}
	}

	return result, nil
}

// SaveCategoryAttributeConfigs saves all category attribute configurations.
// Existing configurations omitted from the submission are removed.
func SaveCategoryAttributeConfigs(
	ctx context.Context,
	categoryID int64,
	inputs []CategoryAttributeInput,
) error {
	if categoryID <= 0 {
		return fmt.Errorf("SaveCategoryAttributeConfigs: invalid category ID")
	}

	seen := make(map[int64]bool, len(inputs))

	for _, input := range inputs {
		if input.AttributeID <= 0 {
			return fmt.Errorf("SaveCategoryAttributeConfigs: invalid attribute ID")
		}

		if seen[input.AttributeID] {
			return fmt.Errorf("SaveCategoryAttributeConfigs: duplicate attribute ID %d", input.AttributeID)
		}
		seen[input.AttributeID] = true

		if input.ValueScope != "product" && input.ValueScope != "version" {
			return fmt.Errorf("SaveCategoryAttributeConfigs: invalid value scope")
		}

		if input.SortOrder < 1 {
			return fmt.Errorf("SaveCategoryAttributeConfigs: sort order must be greater than zero")
		}
	}

	return db.WithTx(ctx, func(txCtx context.Context) error {
		existing, err := odm_model.ListCategoryAttributes(txCtx, categoryID)
		if err != nil {
			return fmt.Errorf("SaveCategoryAttributeConfigs: %w", err)
		}

		existingByAttributeID := make(map[int64]*odm_model.CategoryAttribute, len(existing))
		for _, configuration := range existing {
			existingByAttributeID[configuration.AttributeID] = configuration
		}

		for _, input := range inputs {
			attribute, err := odm_model.GetAttributeByID(txCtx, input.AttributeID)
			if err != nil {
				return fmt.Errorf("SaveCategoryAttributeConfigs: %w", err)
			}

			if attribute.Status != "enabled" {
				return fmt.Errorf("SaveCategoryAttributeConfigs: attribute %d is disabled", input.AttributeID)
			}

			configuration := existingByAttributeID[input.AttributeID]

			if configuration == nil {
				configuration = &odm_model.CategoryAttribute{
					CategoryID:  categoryID,
					AttributeID: input.AttributeID,
					ValueScope:  input.ValueScope,
					Required:    input.Required,
					Visible:     input.Visible,
					Editable:    input.Editable,
					SortOrder:   input.SortOrder,
				}

				if err := odm_model.CreateCategoryAttribute(txCtx, configuration); err != nil {
					return fmt.Errorf("SaveCategoryAttributeConfigs: %w", err)
				}
			} else {
				configuration.ValueScope = input.ValueScope
				configuration.Required = input.Required
				configuration.Visible = input.Visible
				configuration.Editable = input.Editable
				configuration.SortOrder = input.SortOrder

				if err := odm_model.UpdateCategoryAttribute(txCtx, configuration); err != nil {
					return fmt.Errorf("SaveCategoryAttributeConfigs: %w", err)
				}
			}
		}

		for _, configuration := range existing {
			if !seen[configuration.AttributeID] {
				if err := odm_model.DeleteCategoryAttribute(
					txCtx,
					categoryID,
					configuration.ID,
				); err != nil {
					return fmt.Errorf("SaveCategoryAttributeConfigs: %w", err)
				}
			}
		}

		return nil
	})
}
