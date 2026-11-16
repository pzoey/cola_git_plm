// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"

	"github.com/stretchr/testify/require"
)

func TestWizardAttributesUseCurrentConfiguration(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	attribute := &odm_model.Attribute{
		AttributeCode: "wizard-colour", AttributeName: "颜色", DataType: "select", Status: "enabled",
		OptionsJSON: `[{"label":"红色","value":"red"},{"label":"蓝色","value":"blue"}]`, DefaultValue: "red",
	}
	_, err := db.GetEngine(ctx).Insert(attribute)
	require.NoError(t, err)
	config := &odm_model.CategoryAttribute{
		CategoryID: 999999, AttributeID: attribute.ID, ValueScope: "product",
		Visible: true, Editable: true, Required: true, SortOrder: 1,
	}
	_, err = db.GetEngine(ctx).Insert(config)
	require.NoError(t, err)
	inherited := []*odm_model.AttributeValue{
		{AttributeID: attribute.ID, ValueJSON: `"blue"`},
		{AttributeID: attribute.ID + 1000, ValueJSON: `"obsolete"`},
	}
	values, err := buildWizardAttributeValues(ctx, config.CategoryID, "product", inherited, nil)
	require.NoError(t, err)
	require.Len(t, values, 1)
	require.Equal(t, `"blue"`, values[0].ValueJSON)

	// A removed historical choice is replaced by the current valid default.
	inherited[0].ValueJSON = `"removed"`
	values, err = buildWizardAttributeValues(ctx, config.CategoryID, "product", inherited, nil)
	require.NoError(t, err)
	require.Equal(t, `"red"`, values[0].ValueJSON)

	// Explicit edits must pass current option and required-field validation.
	_, err = buildWizardAttributeValues(ctx, config.CategoryID, "product", inherited, map[int64]string{attribute.ID: `["removed"]`})
	require.ErrorContains(t, err, "无效选项")
	_, err = buildWizardAttributeValues(ctx, config.CategoryID, "product", inherited, map[int64]string{attribute.ID: `[""]`})
	require.ErrorContains(t, err, "必填")
	_, err = buildWizardAttributeValues(ctx, config.CategoryID, "version", inherited, map[int64]string{attribute.ID: `["red"]`})
	require.ErrorContains(t, err, "未配置")

	// Non-editable attributes retain their server-side value and reject forged edits.
	config.Editable = false
	require.NoError(t, odm_model.UpdateCategoryAttribute(ctx, config))
	_, err = buildWizardAttributeValues(ctx, config.CategoryID, "product", inherited, map[int64]string{attribute.ID: `["blue"]`})
	require.ErrorContains(t, err, "不可编辑")
	fields, err := ProductWizardAttributes(ctx, config.CategoryID, "product", inherited, nil)
	require.NoError(t, err)
	require.Len(t, fields, 1)
	require.False(t, fields[0].Editable)
	require.Equal(t, "red", fields[0].Value)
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
