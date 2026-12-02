// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"net/url"

	odm_model "gitea.dev/models/odm"
)

type catalogPostedExt struct {
	Form          url.Values
	Values        map[string]any
	Attributes    map[int64]string
	FrozenVersion int
	FrozenJSON    string
}

type catalogPreviousExt struct {
	Exists        bool
	CategoryID    int64
	SchemaVersion int
	ExtJSON       string
}

func carryCompatibleExtValues(doc *SchemaDocument, sourceJSON string) map[string]any {
	carried := map[string]any{}
	if doc == nil {
		return carried
	}
	source := decodeExtJSON(sourceJSON)
	for _, field := range doc.Fields {
		raw, ok := source[field.Key]
		if !ok {
			continue
		}
		value, empty, err := normalizeSchemaValue(field, raw)
		if err != nil || empty {
			continue
		}
		carried[field.Key] = value
	}
	return carried
}

func mergeExtValues(base map[string]any, overlay map[string]any) map[string]any {
	out := make(map[string]any, len(base)+len(overlay))
	for key, value := range base {
		out[key] = value
	}
	for key, value := range overlay {
		out[key] = value
	}
	return out
}

func resolveCatalogExtension(
	ctx context.Context,
	objectType string,
	categoryID int64,
	posted catalogPostedExt,
	previous catalogPreviousExt,
	inheritedJSON string,
	inheritedAttrs []*odm_model.AttributeValue,
	attrScope string,
) (*materialExtension, error) {
	if posted.Form == nil && posted.FrozenVersion > 0 {
		normalized, err := ValidateRecordExtJSON(ctx, objectType, categoryID, posted.FrozenVersion, firstNonEmpty(posted.FrozenJSON, posted.ValuesJSON()))
		if err != nil {
			return nil, err
		}
		return &materialExtension{Version: posted.FrozenVersion, ExtJSON: normalized, UseSchema: true}, nil
	}

	if previous.Exists && previous.SchemaVersion <= 0 && previous.CategoryID == categoryID {
		values, err := buildWizardAttributeValues(ctx, categoryID, attrScope, inheritedAttrs, posted.Attributes)
		if err != nil {
			return nil, err
		}
		return &materialExtension{AttributeValues: values}, nil
	}

	if previous.Exists && previous.SchemaVersion > 0 && previous.CategoryID == categoryID {
		doc, err := catalogSchemaDocument(ctx, objectType, categoryID, previous.SchemaVersion)
		if err != nil {
			return nil, fieldConfigError(fmt.Errorf("读取%s Schema 失败：%w", SchemaObjectLabel(objectType), err))
		}
		extValues := posted.Values
		if posted.Form == nil && extValues == nil {
			extValues = decodeExtJSON(firstNonEmpty(posted.FrozenJSON, previous.ExtJSON))
		}
		extJSON, err := buildCatalogExt(doc, categoryID, posted.Form, extValues)
		if err != nil {
			return nil, err
		}
		return &materialExtension{Version: previous.SchemaVersion, ExtJSON: extJSON, UseSchema: true}, nil
	}

	doc, version, err := activeCatalogSchema(ctx, objectType, categoryID)
	if err != nil {
		return nil, err
	}
	if doc != nil {
		base := carryCompatibleExtValues(doc, firstNonEmpty(inheritedJSON, previous.ExtJSON))
		if posted.Form != nil {
			formValues, err := catalogExtValues(doc, categoryID, posted.Form, nil)
			if err != nil {
				return nil, err
			}
			base = mergeExtValues(base, formValues)
			normalized, err := doc.ValidateData(base)
			if err != nil {
				return nil, err
			}
			extJSON, err := encodeExtJSON(normalized)
			if err != nil {
				return nil, err
			}
			return &materialExtension{Version: version, ExtJSON: extJSON, UseSchema: true}, nil
		}
		extValues := mergeExtValues(base, posted.Values)
		extJSON, err := buildCatalogExt(doc, categoryID, nil, extValues)
		if err != nil {
			return nil, err
		}
		return &materialExtension{Version: version, ExtJSON: extJSON, UseSchema: true}, nil
	}

	values, err := buildWizardAttributeValues(ctx, categoryID, attrScope, inheritedAttrs, posted.Attributes)
	if err != nil {
		return nil, err
	}
	return &materialExtension{AttributeValues: values}, nil
}

func (p catalogPostedExt) ValuesJSON() string {
	if p.FrozenJSON != "" {
		return p.FrozenJSON
	}
	encoded, err := encodeExtJSON(p.Values)
	if err != nil {
		return ""
	}
	return encoded
}

func versionSchemaCategoryID(product *odm_model.Product, version *odm_model.ProductVersion) int64 {
	if version != nil && version.SchemaCategoryID > 0 {
		return version.SchemaCategoryID
	}
	if product != nil {
		return product.CategoryID
	}
	return 0
}

func catalogExtForm(
	ctx context.Context,
	objectType, categoryName string,
	categoryID int64,
	storedVersion int,
	storedJSON string,
	useStored bool,
	posted url.Values,
	baseValues map[string]any,
	errs FieldErrors,
) (*CatalogExtFormSection, error) {
	if categoryID <= 0 {
		return nil, nil
	}
	if useStored {
		if storedVersion <= 0 {
			return nil, nil
		}
		doc, err := catalogSchemaDocument(ctx, objectType, categoryID, storedVersion)
		if err != nil {
			return &CatalogExtFormSection{
				CategoryID: categoryID, CategoryName: categoryName,
				SchemaVersion: storedVersion, LoadError: err.Error(),
			}, nil
		}
		if doc == nil {
			return nil, nil
		}
		values := decodeExtJSON(storedJSON)
		if posted != nil {
			values = doc.ReadForm(posted, CatalogExtPrefix(categoryID))
		}
		return &CatalogExtFormSection{
			CategoryID: categoryID, CategoryName: categoryName, SchemaVersion: storedVersion,
			Fields: catalogFormFields(doc, categoryID, values, errs),
		}, nil
	}

	doc, version, err := activeCatalogSchema(ctx, objectType, categoryID)
	if err != nil {
		return &CatalogExtFormSection{
			CategoryID: categoryID, CategoryName: categoryName, LoadError: err.Error(),
		}, nil
	}
	if doc == nil {
		return nil, nil
	}
	values := carryCompatibleExtValues(doc, "")
	if baseValues != nil {
		values = mergeExtValues(values, baseValues)
	}
	if posted != nil {
		values = mergeExtValues(values, doc.ReadForm(posted, CatalogExtPrefix(categoryID)))
	}
	return &CatalogExtFormSection{
		CategoryID: categoryID, CategoryName: categoryName, SchemaVersion: version,
		Fields: catalogFormFields(doc, categoryID, values, errs),
	}, nil
}

// ProductExtForm returns the product-master schema form, or nil for the legacy path.
func ProductExtForm(ctx context.Context, product *odm_model.Product, selectedCategoryID int64, posted url.Values, inheritedJSON string) (*CatalogExtFormSection, error) {
	categoryName := ""
	if selectedCategoryID > 0 {
		if category, err := odm_model.GetCategoryByID(ctx, selectedCategoryID); err == nil && category != nil {
			categoryName = category.Name
		}
	}
	useStored := product != nil && product.ID > 0 && product.SchemaVersion > 0 && product.CategoryID == selectedCategoryID
	storedVersion, storedJSON := 0, ""
	if product != nil {
		storedVersion, storedJSON = product.SchemaVersion, product.ExtJSON
	}
	if product != nil && product.ID > 0 && product.SchemaVersion <= 0 && product.CategoryID == selectedCategoryID {
		return nil, nil
	}
	base := carryCompatibleExtValues(nil, inheritedJSON)
	if inheritedJSON != "" {
		if doc, _, err := activeCatalogSchema(ctx, odm_model.SchemaObjectProduct, selectedCategoryID); err == nil && doc != nil {
			base = carryCompatibleExtValues(doc, inheritedJSON)
		}
	}
	return catalogExtForm(ctx, odm_model.SchemaObjectProduct, categoryName, selectedCategoryID, storedVersion, storedJSON, useStored, posted, base, nil)
}

// VersionExtForm returns the product-version schema form, or nil for the legacy path.
func VersionExtForm(ctx context.Context, product *odm_model.Product, version *odm_model.ProductVersion, selectedCategoryID int64, posted url.Values, inheritedJSON string) (*CatalogExtFormSection, error) {
	if selectedCategoryID <= 0 {
		selectedCategoryID = versionSchemaCategoryID(product, version)
	}
	categoryName := ""
	if selectedCategoryID > 0 {
		if category, err := odm_model.GetCategoryByID(ctx, selectedCategoryID); err == nil && category != nil {
			categoryName = category.Name
		}
	}
	useStored := version != nil && version.ID > 0 && version.SchemaVersion > 0 && versionSchemaCategoryID(product, version) == selectedCategoryID
	storedVersion, storedJSON := 0, ""
	if version != nil {
		storedVersion, storedJSON = version.SchemaVersion, version.ExtJSON
	}
	if version != nil && version.ID > 0 && version.SchemaVersion <= 0 && versionSchemaCategoryID(product, version) == selectedCategoryID {
		return nil, nil
	}
	base := map[string]any{}
	if inheritedJSON != "" {
		if doc, _, err := activeCatalogSchema(ctx, odm_model.SchemaObjectProductVersion, selectedCategoryID); err == nil && doc != nil {
			base = carryCompatibleExtValues(doc, inheritedJSON)
		}
	}
	return catalogExtForm(ctx, odm_model.SchemaObjectProductVersion, categoryName, selectedCategoryID, storedVersion, storedJSON, useStored, posted, base, nil)
}

func ProductExtForDisplay(ctx context.Context, product *odm_model.Product) *CatalogExtView {
	if product == nil {
		return &CatalogExtView{}
	}
	return CatalogExtForDisplay(ctx, odm_model.SchemaObjectProduct, product.CategoryID, product.SchemaVersion, product.ExtJSON)
}

func VersionExtForDisplay(ctx context.Context, product *odm_model.Product, version *odm_model.ProductVersion) *CatalogExtView {
	if version == nil {
		return &CatalogExtView{}
	}
	return CatalogExtForDisplay(ctx, odm_model.SchemaObjectProductVersion, versionSchemaCategoryID(product, version), version.SchemaVersion, version.ExtJSON)
}

func applyExtensionToProduct(product *odm_model.Product, ext *materialExtension) {
	if product == nil || ext == nil {
		return
	}
	product.SchemaVersion = ext.Version
	product.ExtJSON = ext.ExtJSON
}

func applyExtensionToVersion(version *odm_model.ProductVersion, categoryID int64, ext *materialExtension) {
	if version == nil || ext == nil {
		return
	}
	version.SchemaVersion = ext.Version
	version.ExtJSON = ext.ExtJSON
	if ext.UseSchema {
		version.SchemaCategoryID = categoryID
	}
}

func createAttributeValuesIfLegacy(ctx context.Context, ext *materialExtension, assign func(*odm_model.AttributeValue)) error {
	if ext == nil || ext.UseSchema || len(ext.AttributeValues) == 0 {
		return nil
	}
	for _, value := range ext.AttributeValues {
		assign(value)
	}
	return odm_model.CreateAttributeValues(ctx, ext.AttributeValues)
}
