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
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil {
		return err
	}
	categoryID := versionSchemaCategoryID(product, version)
	extension, err := resolveCatalogExtension(ctx, odm_model.SchemaObjectProductVersion, categoryID, catalogPostedExt{
		Form: extForm,
	}, catalogPreviousExt{
		Exists: true, CategoryID: categoryID, SchemaVersion: version.SchemaVersion, ExtJSON: version.ExtJSON,
	}, "")
	if err != nil {
		return err
	}
	applyExtensionToVersion(version, categoryID, extension)
	version.VersionName = strings.TrimSpace(name)
	version.Description = strings.TrimSpace(description)
	_, err = db.GetEngine(ctx).ID(versionID).Cols("version_name", "description", "schema_category_id", "schema_version", "ext_json").Update(version)
	return err
}
