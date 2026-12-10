// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/url"
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"

	"github.com/stretchr/testify/require"
)

// Test schemas of the product wizard. Version 2 removes the "blue" choice and
// adds an optional field; removing an option only warns when publishing.
const (
	wizardProductSchemaV1 = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "title": "向导产品字段",
  "additionalProperties": false,
  "required": ["colour"],
  "properties": {
    "colour": {"title": "颜色", "x-control": "select", "type": "string", "enum": ["red", "blue"], "x-enum-labels": ["红色", "蓝色"]},
    "origin_note": {"title": "产地说明", "x-control": "text", "type": "string", "maxLength": 20}
  }
}`
	wizardProductSchemaV2 = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "title": "向导产品字段",
  "additionalProperties": false,
  "required": ["colour"],
  "properties": {
    "colour": {"title": "颜色", "x-control": "select", "type": "string", "enum": ["red"], "x-enum-labels": ["红色"]},
    "origin_note": {"title": "产地说明", "x-control": "text", "type": "string", "maxLength": 20},
    "batch_no": {"title": "批次说明", "x-control": "text", "type": "string", "maxLength": 20}
  }
}`
)

// TestWizardExtensionUsesCurrentSchema replaces the old
// TestWizardAttributesUseCurrentConfiguration (attribute library, removed by
// migration v452). The wizard now inherits ext_json of the source record and
// validates it against the category Schema in force.
func TestWizardExtensionUsesCurrentSchema(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	category := &odm_model.Category{Code: "wizard-ext-cat", Name: "向导扩展分类", CategoryType: odm_model.CategoryTypeProduct, Status: "enabled"}
	_, err := db.GetEngine(ctx).Insert(category)
	require.NoError(t, err)
	prefix := CatalogExtPrefix(category.ID)

	// Old: inherited values are kept only for attributes configured on the
	// category; the obsolete one is dropped.
	v1 := publishCatalogTestSchema(t, env.Doer, odm_model.SchemaObjectProduct, category.ID, wizardProductSchemaV1)
	doc1, active, err := LoadActiveSchema(ctx, odm_model.SchemaObjectProduct, category.ID)
	require.NoError(t, err)
	require.Equal(t, v1, active)
	require.Equal(t, map[string]any{"colour": "blue"}, carryCompatibleExtValues(doc1, `{"colour":"blue","obsolete_key":"x"}`))

	// Old: a removed historical choice no longer survives. Schema fields have
	// no default value, so the inherited choice is dropped and the required
	// field has to be selected again.
	v2 := publishCatalogTestSchema(t, env.Doer, odm_model.SchemaObjectProduct, category.ID, wizardProductSchemaV2)
	require.Greater(t, v2, v1)
	doc2, active, err := LoadActiveSchema(ctx, odm_model.SchemaObjectProduct, category.ID)
	require.NoError(t, err)
	require.Equal(t, v2, active)
	require.Empty(t, carryCompatibleExtValues(doc2, `{"colour":"blue"}`))
	_, err = resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, category.ID, catalogPostedExt{}, catalogPreviousExt{}, `{"colour":"blue"}`)
	require.ErrorContains(t, err, "为必填项")
	extension, err := resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, category.ID,
		catalogPostedExt{Form: url.Values{prefix + "colour": {"red"}}}, catalogPreviousExt{}, `{"colour":"blue"}`)
	require.NoError(t, err)
	require.Equal(t, v2, extension.Version)
	require.JSONEq(t, `{"colour":"red"}`, extension.ExtJSON)

	// Old: explicit edits must pass the current option and required-field
	// validation.
	_, err = resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, category.ID,
		catalogPostedExt{Form: url.Values{prefix + "colour": {"blue"}}}, catalogPreviousExt{}, "")
	require.ErrorContains(t, err, "不是有效选项")
	_, err = resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, category.ID,
		catalogPostedExt{Form: url.Values{prefix + "origin_note": {"南方"}}}, catalogPreviousExt{}, "")
	require.ErrorContains(t, err, "为必填项")

	// Old: a field configured for another scope was rejected ("未配置"). Now a
	// field of another category, or one the Schema does not have, is rejected.
	_, err = resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, category.ID,
		catalogPostedExt{Form: url.Values{CatalogExtPrefix(category.ID+1) + "colour": {"red"}}}, catalogPreviousExt{}, "")
	require.ErrorContains(t, err, "提交的内容与当前分类不符")
	_, err = resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, category.ID,
		catalogPostedExt{Form: url.Values{prefix + "colour": {"red"}, prefix + "forged": {"x"}}}, catalogPreviousExt{}, "")
	require.ErrorContains(t, err, "不属于当前分类")

	// Old: a non-editable attribute kept its server-side value and rejected
	// forged edits. Now a record keeps the Schema version and values it was
	// saved with: nothing posted keeps them, a key only the newer version has
	// is rejected, and the choice removed from v2 stays valid under v1.
	previous := catalogPreviousExt{Exists: true, CategoryID: category.ID, SchemaVersion: v1, ExtJSON: `{"colour":"blue"}`}
	extension, err = resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, category.ID, catalogPostedExt{}, previous, "")
	require.NoError(t, err)
	require.Equal(t, v1, extension.Version)
	require.JSONEq(t, `{"colour":"blue"}`, extension.ExtJSON)
	_, err = resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, category.ID,
		catalogPostedExt{Form: url.Values{prefix + "colour": {"blue"}, prefix + "batch_no": {"B1"}}}, previous, "")
	require.ErrorContains(t, err, "不属于当前分类")
	extension, err = resolveCatalogExtension(ctx, odm_model.SchemaObjectProduct, category.ID,
		catalogPostedExt{Form: url.Values{prefix + "colour": {"blue"}}}, previous, "")
	require.NoError(t, err)
	require.Equal(t, v1, extension.Version)
	require.JSONEq(t, `{"colour":"blue"}`, extension.ExtJSON)
}

func TestProductEvolutionRejectsUnreadableSourceBeforeCreatingResources(t *testing.T) {
	env := setupTaskTestEnv(t)
	outsider := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 3})
	version, err := CreateProductVersionFromRelease(t.Context(), outsider, ProductVersionFromReleaseInput{
		ProductID: env.Product.ID, ReleaseID: 999999, VersionCode: "V-next",
	})
	require.Nil(t, version)
	require.True(t, IsErrProductNotExist(err))
	product, err := DeriveProductFromRelease(t.Context(), outsider, DeriveProductInput{
		SourceProductID: env.Product.ID, SourceReleaseID: 999999,
		ProductCode: "derived-private", ProductName: "No access", VersionCode: "V1",
	})
	require.Nil(t, product)
	require.True(t, IsErrProductNotExist(err))
}
