// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/require"
)

func TestPublishedSchemaColumnsBackfillAndMaterialValues(t *testing.T) {
	doer, _, _ := requirementTestEnv(t)
	ctx := t.Context()
	category := &odm_model.Category{
		Name: "字段目录测试", Code: "schema-columns-test", CategoryType: odm_model.CategoryTypeMaterial, Status: "enabled",
	}
	_, err := db.GetEngine(ctx).Insert(category)
	require.NoError(t, err)
	old := &odm_model.SchemaDefinition{
		ObjectType: odm_model.SchemaObjectMaterial, CategoryID: category.ID, Version: 1,
		Status: odm_model.SchemaStatusPublished, Enabled: true, SchemaJSON: schemaTestJSON,
	}
	require.NoError(t, odm_model.InsertSchemaDefinition(ctx, old))
	require.NoError(t, SyncPublishedSchemaObjectColumns(ctx))
	require.NoError(t, SyncPublishedSchemaObjectColumns(ctx))
	count, err := db.GetEngine(ctx).Where("schema_definition_id = ?", old.ID).Count(new(odm_model.BusinessObjectColumn))
	require.NoError(t, err)
	require.EqualValues(t, 8, count)

	draft := &odm_model.SchemaDefinition{
		ObjectType: old.ObjectType, CategoryID: category.ID, Version: 2,
		Status: odm_model.SchemaStatusDraft, SchemaJSON: schemaTestJSON,
	}
	require.NoError(t, odm_model.InsertSchemaDefinition(ctx, draft))
	count, err = db.GetEngine(ctx).Where("schema_definition_id = ?", draft.ID).Count(new(odm_model.BusinessObjectColumn))
	require.NoError(t, err)
	require.Zero(t, count)
	_, err = PublishSchemaVersion(ctx, doer, draft.ObjectType, draft.CategoryID, draft.Version, true)
	require.NoError(t, err)
	count, err = db.GetEngine(ctx).Where("schema_definition_id = ?", draft.ID).Count(new(odm_model.BusinessObjectColumn))
	require.NoError(t, err)
	require.EqualValues(t, 8, count)

	columns, err := MaterialSchemaListColumns(ctx)
	require.NoError(t, err)
	for _, column := range columns {
		if column.Key != fmt.Sprintf("schema:%d:sample_select", category.ID) {
			continue
		}
		material := &odm_model.Material{CategoryID: category.ID, SchemaVersion: 1, ExtJSON: `{"sample_select":"a"}`}
		require.Equal(t, "甲", column.Text(material))
		require.Empty(t, column.Text(&odm_model.Material{CategoryID: category.ID + 1, SchemaVersion: 1, ExtJSON: material.ExtJSON}))
		require.Empty(t, column.Text(&odm_model.Material{CategoryID: category.ID, SchemaVersion: 0, ExtJSON: material.ExtJSON}))
		data, err := BuildListWorkbook("物料", []*ListColumn{column}, []any{material})
		require.NoError(t, err)
		require.NotEmpty(t, data)
		return
	}
	t.Fatal("published material Schema field missing from list columns")
}
