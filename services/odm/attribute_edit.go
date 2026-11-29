// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// EditableAttributeFields uses saved values verbatim, including historical
// options; creation defaults must never overwrite a value during an edit.
func EditableAttributeFields(ctx context.Context, categoryID int64, scope string, existing []*odm_model.AttributeValue, submitted map[int64]string) ([]WizardAttribute, error) {
	configs, err := odm_model.ListCategoryAttributes(ctx, categoryID)
	if err != nil {
		return nil, err
	}
	old := make(map[int64]string)
	for _, value := range existing {
		old[value.AttributeID] = attributeInput(value.ValueJSON)
	}
	fields := make([]WizardAttribute, 0)
	for _, config := range configs {
		if config.ValueScope != scope || !config.Visible {
			continue
		}
		attribute, err := odm_model.GetAttributeByID(ctx, config.AttributeID)
		if err != nil {
			return nil, err
		}
		raw := old[attribute.ID]
		editable := config.Editable && attribute.Status == "enabled"
		if input, ok := submitted[attribute.ID]; ok && editable {
			raw = input
		}
		if submitted != nil && editable {
			if _, ok := submitted[attribute.ID]; !ok {
				raw = ""
			}
		}
		var selected []string
		if json.Unmarshal([]byte(raw), &selected) != nil {
			selected = []string{raw}
		}
		field := WizardAttribute{ID: attribute.ID, Name: attribute.AttributeName, Unit: attribute.Unit,
			DataType: attribute.DataType, Required: config.Required && editable, Editable: editable}
		if len(selected) > 0 {
			field.Value = selected[0]
		}
		var options []AttributeOption
		if attribute.OptionsJSON != "" {
			if err := json.Unmarshal([]byte(attribute.OptionsJSON), &options); err != nil {
				return nil, err
			}
		}
		known := make(map[string]bool)
		for _, option := range options {
			chosen := false
			for _, value := range selected {
				chosen = chosen || value == option.Value
			}
			known[option.Value] = true
			field.Options = append(field.Options, WizardAttributeOption{Value: option.Value, Label: option.Label, Selected: chosen})
		}
		if attribute.DataType == "select" || attribute.DataType == "multi_select" {
			for _, value := range selected {
				if value != "" && !known[value] {
					field.Options = append(field.Options, WizardAttributeOption{Value: value, Label: value + "（历史值）", Selected: true})
				}
			}
		}
		fields = append(fields, field)
	}
	return fields, nil
}

// saveEditableAttributes updates only active, visible, editable bindings.
// Removed, hidden and read-only bindings keep their stored values.
func saveEditableAttributes(ctx context.Context, categoryID int64, scope string, ownerID int64, submitted map[int64]string) error {
	configs, err := odm_model.ListCategoryAttributes(ctx, categoryID)
	if err != nil {
		return err
	}
	column := "product_id"
	if scope == "version" {
		column = "product_version_id"
	} else if scope == "material" {
		column = "material_id"
	}
	allowed := make(map[int64]bool)
	for _, config := range configs {
		if config.ValueScope != scope || !config.Visible || !config.Editable {
			continue
		}
		attribute, err := odm_model.GetAttributeByID(ctx, config.AttributeID)
		if err != nil {
			return err
		}
		if attribute.Status != "enabled" {
			continue
		}
		allowed[attribute.ID] = true
		old := new(odm_model.AttributeValue)
		has, err := db.GetEngine(ctx).Where(column+" = ? AND attribute_id = ?", ownerID, attribute.ID).Get(old)
		if err != nil {
			return err
		}
		raw := submitted[attribute.ID]
		// An unchanged historical value survives a later option/type change.
		if has && attributeInput(old.ValueJSON) == raw {
			continue
		}
		typed, empty, err := normalizeProductAttribute(attribute, raw)
		if err != nil {
			return fmt.Errorf("属性 [%s]：%w", attribute.AttributeName, err)
		}
		if empty && config.Required {
			return fmt.Errorf("属性 [%s] 为必填项", attribute.AttributeName)
		}
		if _, err := db.GetEngine(ctx).Where(column+" = ? AND attribute_id = ?", ownerID, attribute.ID).Delete(new(odm_model.AttributeValue)); err != nil {
			return err
		}
		if !empty {
			encoded, err := json.Marshal(typed)
			if err != nil {
				return err
			}
			value := &odm_model.AttributeValue{AttributeID: attribute.ID, ValueJSON: string(encoded)}
			if scope == "version" {
				value.ProductVersionID = ownerID
			} else {
				if scope == "material" {
					value.MaterialID = ownerID
				} else {
					value.ProductID = ownerID
				}
			}
			if err := odm_model.CreateAttributeValues(ctx, []*odm_model.AttributeValue{value}); err != nil {
				return err
			}
		}
	}
	for id := range submitted {
		if !allowed[id] {
			return fmt.Errorf("提交了未配置或不可编辑的属性：%d", id)
		}
	}
	return nil
}

// UpdateProductVersionInfo edits version metadata without renaming its branch,
// changing its state, or modifying any immutable Release snapshots.
func UpdateProductVersionInfo(ctx context.Context, doer *user_model.User, productID, versionID int64, name, description string, attributes map[int64]string) error {
	return UpdateProductVersionInfoWithExt(ctx, doer, productID, versionID, name, description, attributes, nil)
}

func UpdateProductVersionInfoWithExt(ctx context.Context, doer *user_model.User, productID, versionID int64, name, description string, attributes map[int64]string, extForm url.Values) error {
	if utf8.RuneCountInString(strings.TrimSpace(name)) > 255 {
		return fmt.Errorf("版本名称不能超过 255 字")
	}
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return err
	}
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return err
	}
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil {
		return err
	}
	categoryID := versionSchemaCategoryID(product, version)
	extension, err := resolveCatalogExtension(ctx, odm_model.SchemaObjectProductVersion, categoryID, catalogPostedExt{
		Form: extForm, Attributes: attributes,
	}, catalogPreviousExt{
		Exists: true, CategoryID: categoryID, SchemaVersion: version.SchemaVersion, ExtJSON: version.ExtJSON,
	}, "", nil, "version")
	if err != nil {
		return err
	}
	applyExtensionToVersion(version, categoryID, extension)
	version.VersionName = strings.TrimSpace(name)
	version.Description = strings.TrimSpace(description)
	return db.WithTx(ctx, func(ctx context.Context) error {
		if !extension.UseSchema {
			if err := saveEditableAttributes(ctx, product.CategoryID, "version", versionID, attributes); err != nil {
				return err
			}
		}
		_, err := db.GetEngine(ctx).ID(versionID).Cols("version_name", "description", "schema_category_id", "schema_version", "ext_json").Update(version)
		return err
	})
}

// VersionAttributeDisplays reads version-owned values rather than product values.
func VersionAttributeDisplays(ctx context.Context, categoryID, versionID int64) ([]ProductAttributeDisplay, error) {
	values, err := ListVersionAttributeValues(ctx, versionID)
	if err != nil {
		return nil, err
	}
	configs, err := odm_model.ListCategoryAttributes(ctx, categoryID)
	if err != nil {
		return nil, err
	}
	old := make(map[int64]string)
	for _, value := range values {
		old[value.AttributeID] = value.ValueJSON
	}
	items := make([]ProductAttributeDisplay, 0)
	for _, config := range configs {
		if config.ValueScope != "version" || !config.Visible {
			continue
		}
		attribute, err := odm_model.GetAttributeByID(ctx, config.AttributeID)
		if err != nil {
			return nil, err
		}
		display := formatProductAttributeValue(attribute, old[attribute.ID])
		items = append(items, ProductAttributeDisplay{AttributeID: attribute.ID, AttributeName: attribute.AttributeName,
			Unit: attribute.Unit, DataType: attribute.DataType, HasValue: strings.TrimSpace(display) != "", DisplayValue: display})
	}
	return items, nil
}
