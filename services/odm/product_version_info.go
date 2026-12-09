// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// UpdateProductVersionInfo edits version metadata without renaming its branch,
// changing its state, or modifying any immutable Release snapshots.
func UpdateProductVersionInfo(ctx context.Context, doer *user_model.User, productID, versionID int64, name, description string) error {
	return UpdateProductVersionInfoWithExt(ctx, doer, productID, versionID, name, description, nil)
}

// UpdateProductVersionInfoWithExt also saves the product-version extension
// fields posted with the form.
func UpdateProductVersionInfoWithExt(ctx context.Context, doer *user_model.User, productID, versionID int64, name, description string, extForm url.Values) error {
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
	return odm_model.WithProductVersionCoordination(ctx, versionID, func(tx context.Context, version *odm_model.ProductVersion) error {
		if version.ProductID != productID {
			return ErrProductNotExist
		}
		categoryID := versionSchemaCategoryID(product, version)
		extension, err := resolveCatalogExtension(tx, odm_model.SchemaObjectProductVersion, categoryID, catalogPostedExt{
			Form: extForm,
		}, catalogPreviousExt{
			Exists: true, CategoryID: categoryID, SchemaVersion: version.SchemaVersion, ExtJSON: version.ExtJSON,
		}, "")
		if err != nil {
			return err
		}
		next := *version
		applyExtensionToVersion(&next, categoryID, extension)
		next.VersionName = strings.TrimSpace(name)
		next.Description = strings.TrimSpace(description)
		if next.VersionName == version.VersionName && next.Description == version.Description &&
			next.SchemaCategoryID == version.SchemaCategoryID && next.SchemaVersion == version.SchemaVersion && next.ExtJSON == version.ExtJSON {
			return nil
		}
		var before *SchemeState
		if isUnboundScheme(version) {
			before, err = schemeState(tx, version)
			if err != nil {
				return err
			}
		}
		if _, err := db.GetEngine(tx).ID(versionID).Cols("version_name", "description", "schema_category_id", "schema_version", "ext_json").Update(&next); err != nil {
			return err
		}
		if before != nil {
			return recordSchemeSnapshot(tx, &next, doer.ID, "edit_scheme", "修改方案资料", before)
		}
		return nil
	})
}
