// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
)

// CatalogExtPrefix is the form-name prefix of extension fields for a shared
// category (material, product master or product version). The category ID is
// part of the name, so posted fields of another category are rejected.
func CatalogExtPrefix(categoryID int64) string {
	return SchemaFormPrefix + strconv.FormatInt(categoryID, 10) + "."
}

// CatalogExtFormSection is the extension-field block of one category schema.
type CatalogExtFormSection struct {
	CategoryID    int64
	CategoryName  string
	SchemaVersion int
	Fields        []*SchemaFormField
	LoadError     string
}

// CatalogExtValue is one extension field shown on a detail page.
type CatalogExtValue struct {
	Label string
	Value string
}

// CatalogExtView is the read-only extension block of a catalog record.
type CatalogExtView struct {
	SchemaVersion int
	Fields        []*CatalogExtValue
	Error         string
}

func activeCatalogSchema(ctx context.Context, objectType string, categoryID int64) (*SchemaDocument, int, error) {
	doc, version, err := LoadActiveSchema(ctx, objectType, categoryID)
	if errors.Is(err, ErrSchemaNotActive) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fieldConfigError(fmt.Errorf("读取%s Schema 失败：%w", SchemaObjectLabel(objectType), err))
	}
	return doc, version, nil
}

func catalogSchemaDocument(ctx context.Context, objectType string, categoryID int64, version int) (*SchemaDocument, error) {
	if version <= 0 || categoryID <= 0 {
		return nil, nil
	}
	doc, _, err := LoadSchemaDocument(ctx, objectType, categoryID, version)
	if err != nil {
		return nil, err
	}
	return doc, nil
}

func decodeExtJSON(raw string) map[string]any {
	values := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return values
	}
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return map[string]any{}
	}
	return values
}

func catalogExtValues(doc *SchemaDocument, categoryID int64, form url.Values, extValues map[string]any) (map[string]any, error) {
	if form == nil {
		values := make(map[string]any, len(extValues))
		for key, value := range extValues {
			values[key] = value
		}
		return values, nil
	}
	prefix := CatalogExtPrefix(categoryID)
	for name := range form {
		if strings.HasPrefix(name, SchemaFormPrefix) && !strings.HasPrefix(name, prefix) {
			return nil, fmt.Errorf("提交的内容与当前分类不符，请刷新页面后重试")
		}
	}
	if doc == nil {
		values := map[string]any{}
		for name, items := range form {
			if key, ok := strings.CutPrefix(name, prefix); ok && strings.TrimSpace(strings.Join(items, "")) != "" {
				values[key] = items
			}
		}
		return values, nil
	}
	if unknown := doc.UnknownFormKeys(form, prefix); len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("字段 %s 不属于当前分类，请刷新页面后重试", strings.Join(unknown, "、"))
	}
	return doc.ReadForm(form, prefix), nil
}

func buildCatalogExt(doc *SchemaDocument, categoryID int64, form url.Values, extValues map[string]any) (string, error) {
	values, err := catalogExtValues(doc, categoryID, form, extValues)
	if err != nil {
		return "", err
	}
	if doc == nil {
		if len(values) > 0 {
			return "", fieldConfigError(errors.New("category schema version has no fields"))
		}
		return "", nil
	}
	normalized, err := doc.ValidateData(values)
	if err != nil {
		return "", err
	}
	return encodeExtJSON(normalized)
}

func catalogFormFields(doc *SchemaDocument, categoryID int64, values map[string]any, errs FieldErrors) []*SchemaFormField {
	fields := doc.FormFields(CatalogExtPrefix(categoryID), values, errs)
	for _, field := range fields {
		field.ID = fmt.Sprintf("odm-catalog-ext-%d-%s", categoryID, strings.ReplaceAll(field.Key, "_", "-"))
	}
	return fields
}

// CatalogExtForDisplay renders stored ext_json with the record's own schema version.
func CatalogExtForDisplay(ctx context.Context, objectType string, categoryID int64, schemaVersion int, extJSON string) *CatalogExtView {
	view := &CatalogExtView{SchemaVersion: schemaVersion}
	if schemaVersion <= 0 {
		return view
	}
	doc, err := catalogSchemaDocument(ctx, objectType, categoryID, schemaVersion)
	if err != nil {
		view.Error = err.Error()
		return view
	}
	if doc == nil {
		view.Error = FieldConfigErrorMessage
		return view
	}
	values := decodeExtJSON(extJSON)
	for _, field := range doc.Fields {
		view.Fields = append(view.Fields, &CatalogExtValue{
			Label: field.Label,
			Value: requirementExtDisplayValue(field, values[field.Key]),
		})
	}
	return view
}

type materialExtension struct {
	Version         int
	ExtJSON         string
	UseSchema       bool
	AttributeValues []*odm_model.AttributeValue
}

func materialKeepsLegacyAttributes(previous *odm_model.Material, categoryID int64) bool {
	return previous != nil && previous.SchemaVersion <= 0 && previous.CategoryID == categoryID
}

func materialUsesFrozenSchema(input MaterialInput) bool {
	return input.ExtForm == nil && input.SchemaVersion > 0
}

func resolveMaterialExtension(ctx context.Context, input MaterialInput, previous *odm_model.Material) (*materialExtension, error) {
	if materialUsesFrozenSchema(input) {
		normalized, err := ValidateRecordExtJSON(ctx, odm_model.SchemaObjectMaterial, input.CategoryID, input.SchemaVersion, input.ExtJSON)
		if err != nil {
			return nil, err
		}
		return &materialExtension{Version: input.SchemaVersion, ExtJSON: normalized, UseSchema: true}, nil
	}

	if materialKeepsLegacyAttributes(previous, input.CategoryID) {
		values, err := buildWizardAttributeValues(ctx, input.CategoryID, "material", nil, input.Attributes)
		if err != nil {
			return nil, err
		}
		return &materialExtension{AttributeValues: values}, nil
	}

	if previous != nil && previous.SchemaVersion > 0 && previous.CategoryID == input.CategoryID {
		doc, err := catalogSchemaDocument(ctx, odm_model.SchemaObjectMaterial, input.CategoryID, previous.SchemaVersion)
		if err != nil {
			return nil, fieldConfigError(fmt.Errorf("读取物料 Schema 失败：%w", err))
		}
		extValues := input.ExtValues
		if input.ExtForm == nil && extValues == nil {
			extValues = decodeExtJSON(firstNonEmpty(input.ExtJSON, previous.ExtJSON))
		}
		extJSON, err := buildCatalogExt(doc, input.CategoryID, input.ExtForm, extValues)
		if err != nil {
			return nil, err
		}
		return &materialExtension{Version: previous.SchemaVersion, ExtJSON: extJSON, UseSchema: true}, nil
	}

	// A workspace draft or API payload without a schema form keeps the
	// original attribute path, even if a Schema has since been activated.
	if input.ExtForm == nil && input.SchemaVersion == 0 && input.ExtValues == nil {
		values, err := buildWizardAttributeValues(ctx, input.CategoryID, "material", nil, input.Attributes)
		if err != nil {
			return nil, err
		}
		return &materialExtension{AttributeValues: values}, nil
	}

	doc, version, err := activeCatalogSchema(ctx, odm_model.SchemaObjectMaterial, input.CategoryID)
	if err != nil {
		return nil, err
	}
	if doc != nil {
		extJSON, err := buildCatalogExt(doc, input.CategoryID, input.ExtForm, input.ExtValues)
		if err != nil {
			return nil, err
		}
		return &materialExtension{Version: version, ExtJSON: extJSON, UseSchema: true}, nil
	}

	values, err := buildWizardAttributeValues(ctx, input.CategoryID, "material", nil, input.Attributes)
	if err != nil {
		return nil, err
	}
	return &materialExtension{AttributeValues: values}, nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// MaterialExtForm returns the schema form block for the selected category, or
// nil when the material should keep the legacy attribute path.
func MaterialExtForm(ctx context.Context, material *odm_model.Material, selectedCategoryID int64, posted url.Values, errs FieldErrors) (*CatalogExtFormSection, error) {
	if selectedCategoryID <= 0 {
		return nil, nil
	}
	category, err := odm_model.GetCategoryByID(ctx, selectedCategoryID)
	if err != nil {
		return nil, err
	}

	if material != nil && material.ID > 0 && material.SchemaVersion > 0 && material.CategoryID == selectedCategoryID {
		doc, err := catalogSchemaDocument(ctx, odm_model.SchemaObjectMaterial, selectedCategoryID, material.SchemaVersion)
		if err != nil {
			return &CatalogExtFormSection{
				CategoryID: selectedCategoryID, CategoryName: category.Name,
				SchemaVersion: material.SchemaVersion, LoadError: err.Error(),
			}, nil
		}
		if doc == nil {
			return nil, nil
		}
		values := decodeExtJSON(material.ExtJSON)
		if posted != nil {
			values = doc.ReadForm(posted, CatalogExtPrefix(selectedCategoryID))
		}
		return &CatalogExtFormSection{
			CategoryID: selectedCategoryID, CategoryName: category.Name,
			SchemaVersion: material.SchemaVersion,
			Fields:        catalogFormFields(doc, selectedCategoryID, values, errs),
		}, nil
	}

	if material != nil && material.ID > 0 && material.SchemaVersion <= 0 && material.CategoryID == selectedCategoryID {
		return nil, nil
	}

	doc, version, err := activeCatalogSchema(ctx, odm_model.SchemaObjectMaterial, selectedCategoryID)
	if err != nil {
		category, _ := odm_model.GetCategoryByID(ctx, selectedCategoryID)
		name := ""
		if category != nil {
			name = category.Name
		}
		return &CatalogExtFormSection{
			CategoryID: selectedCategoryID, CategoryName: name, LoadError: err.Error(),
		}, nil
	}
	if doc == nil {
		return nil, nil
	}
	values := map[string]any{}
	if posted != nil {
		values = doc.ReadForm(posted, CatalogExtPrefix(selectedCategoryID))
	}
	return &CatalogExtFormSection{
		CategoryID: selectedCategoryID, CategoryName: category.Name, SchemaVersion: version,
		Fields: catalogFormFields(doc, selectedCategoryID, values, errs),
	}, nil
}

// MaterialExtForDisplay renders a material's stored schema values.
func MaterialExtForDisplay(ctx context.Context, material *odm_model.Material) *CatalogExtView {
	if material == nil {
		return &CatalogExtView{}
	}
	return CatalogExtForDisplay(ctx, odm_model.SchemaObjectMaterial, material.CategoryID, material.SchemaVersion, material.ExtJSON)
}

// FreezeMaterialSchema stores the resolved schema version and values on the
// input so a workspace draft can be applied later against the same version.
func FreezeMaterialSchema(input *MaterialInput, ext *materialExtension) {
	if input == nil || ext == nil {
		return
	}
	input.SchemaVersion = ext.Version
	input.ExtJSON = ext.ExtJSON
	input.ExtForm = nil
	if ext.UseSchema {
		input.Attributes = nil
		input.ExtValues = decodeExtJSON(ext.ExtJSON)
	}
}
