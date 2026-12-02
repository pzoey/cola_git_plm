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

// resolveCatalogExtension returns the schema version and ext_json to save. A
// record keeps its own schema version while its category is unchanged; a new
// record, or one moved to another category, uses the category's active
// version. Without an active schema the record has only common fields.
func resolveCatalogExtension(
	ctx context.Context,
	objectType string,
	categoryID int64,
	posted catalogPostedExt,
	previous catalogPreviousExt,
	inheritedJSON string,
) (*materialExtension, error) {
	if posted.Form == nil && posted.FrozenVersion > 0 {
		normalized, err := ValidateRecordExtJSON(ctx, objectType, categoryID, posted.FrozenVersion, firstNonEmpty(posted.FrozenJSON, posted.ValuesJSON()))
		if err != nil {
			return nil, err
		}
		return &materialExtension{Version: posted.FrozenVersion, ExtJSON: normalized}, nil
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
		return &materialExtension{Version: previous.SchemaVersion, ExtJSON: extJSON}, nil
	}

	doc, version, err := activeCatalogSchema(ctx, objectType, categoryID)
	if err != nil {
		return nil, err
	}
	if doc == nil {
		if _, err := catalogExtValues(nil, categoryID, posted.Form, nil); err != nil {
			return nil, err
		}
		return &materialExtension{}, nil
	}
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
		return &materialExtension{Version: version, ExtJSON: extJSON}, nil
	}
	extJSON, err := buildCatalogExt(doc, categoryID, nil, mergeExtValues(base, posted.Values))
	if err != nil {
		return nil, err
	}
	return &materialExtension{Version: version, ExtJSON: extJSON}, nil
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

// ProductExtForm returns the product-master schema form, or nil when the
// category has no active schema.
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
	base := carryCompatibleExtValues(nil, inheritedJSON)
	if inheritedJSON != "" {
		if doc, _, err := activeCatalogSchema(ctx, odm_model.SchemaObjectProduct, selectedCategoryID); err == nil && doc != nil {
			base = carryCompatibleExtValues(doc, inheritedJSON)
		}
	}
	return catalogExtForm(ctx, odm_model.SchemaObjectProduct, categoryName, selectedCategoryID, storedVersion, storedJSON, useStored, posted, base, nil)
}

// VersionExtForm returns the product-version schema form, or nil when the
// category has no active schema.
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

// ReleaseSourceVersionExtJSON is the version ext_json a new version or a
// derived product inherits from its source: the snapshot frozen into the
// source release when there is one, otherwise the source version's current
// ext_json (branch and commit sources).
func ReleaseSourceVersionExtJSON(release *odm_model.ProductRelease, version *odm_model.ProductVersion) string {
	if release != nil && release.SchemaVersion > 0 {
		return release.ExtJSON
	}
	if version != nil {
		return version.ExtJSON
	}
	return ""
}

// ReleaseExtForDisplay renders the product version extension snapshot frozen
// into each release with the snapshot's own Schema version. Releases without
// a snapshot (common fields only, or created before the snapshot existed) are
// left out of the map.
func ReleaseExtForDisplay(ctx context.Context, releases []*odm_model.ProductRelease) map[int64]*CatalogExtView {
	views := make(map[int64]*CatalogExtView, len(releases))
	for _, release := range releases {
		if release == nil || release.SchemaVersion <= 0 {
			continue
		}
		views[release.ID] = CatalogExtForDisplay(ctx, odm_model.SchemaObjectProductVersion, release.SchemaCategoryID, release.SchemaVersion, release.ExtJSON)
	}
	return views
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
	version.SchemaCategoryID = 0
	if ext.Version > 0 {
		version.SchemaCategoryID = categoryID
	}
}
