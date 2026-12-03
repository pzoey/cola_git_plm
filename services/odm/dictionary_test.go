// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"testing"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"
	"gitea.dev/modules/setting"

	"github.com/stretchr/testify/require"
)

func TestDictionarySeedAndCustomerSelections(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	installed := setting.InstallLock
	t.Cleanup(func() { setting.InstallLock = installed })
	setting.InstallLock = true
	require.NoError(t, InitializeDictionaries(ctx))

	choices, err := loadDictionaryChoices(ctx, []string{"country_region", "customer_grade"})
	require.NoError(t, err)
	require.Len(t, choices["country_region"].options(true), 249)

	input := CustomerInput{Country: "中国", CustomerGrade: "B+"}
	require.NoError(t, input.validateDictionaries(ctx, nil))
	require.Equal(t, "CN", input.Country)
	require.Equal(t, "B_PLUS", input.CustomerGrade)
	saved := input.toModel(0)
	grade := choices["customer_grade"]
	for _, item := range grade.Items {
		if item.Code == "B_PLUS" {
			require.NoError(t, SaveDictionaryItem(ctx, grade.Dictionary.ID, item.ID, odm_model.DictionaryItem{Label: "B+（历史）", SortOrder: 5}))
		}
	}
	require.NoError(t, InitializeDictionaries(ctx))
	require.ErrorContains(t, input.validateDictionaries(ctx, nil), "客户级别")
	require.NoError(t, input.validateDictionaries(ctx, saved))
	require.NoError(t, LoadCustomerDictionaryLabels(ctx, saved))
	require.Equal(t, "B+（历史）", saved.DictionaryLabels["customer_grade"])

	require.NoError(t, SaveDictionary(ctx, grade.Dictionary.ID, odm_model.Dictionary{Name: grade.Dictionary.Name}))
	options, err := CustomerDictionaryOptions(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, options["customer_grade"])
	for _, item := range options["customer_grade"] {
		require.False(t, item.Active)
	}
}

func TestDictionarySchemaSnapshots(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	require.NoError(t, SaveDictionary(ctx, 0, odm_model.Dictionary{Code: "test_choices", Name: "测试选项", Enabled: true}))
	definitions, err := odm_model.ListDictionariesByCode(ctx, []string{"test_choices"})
	require.NoError(t, err)
	require.Len(t, definitions, 1)
	id := definitions[0].ID
	require.NoError(t, SaveDictionaryItem(ctx, id, 0, odm_model.DictionaryItem{Code: "first", Label: "第一项", SortOrder: 20, Enabled: true}))
	require.NoError(t, SaveDictionaryItem(ctx, id, 0, odm_model.DictionaryItem{Code: "second", Label: "第二项", SortOrder: 10, Enabled: true}))

	raw := `{"type":"object","additionalProperties":false,"properties":{"choice":{"title":"选项","x-control":"select","type":"string","x-dictionary":"test_choices"},"multiple":{"title":"多选","x-control":"multi_select","type":"array","uniqueItems":true,"x-dictionary":"test_choices"}}}`
	before, err := resolveSchemaDictionaryOptions(ctx, raw)
	require.NoError(t, err)
	original, _, _, err := ValidateSchemaJSON(odm_model.SchemaObjectProduct, before)
	require.NoError(t, err)
	require.Equal(t, "second", original.Field("choice").Options[0].Value)

	items, err := odm_model.ListDictionaryItems(ctx, []int64{id})
	require.NoError(t, err)
	require.Equal(t, "second", items[0].Code)
	require.NoError(t, SaveDictionaryItem(ctx, id, items[0].ID, odm_model.DictionaryItem{Label: "第二项", SortOrder: 10}))
	after, err := resolveSchemaDictionaryOptions(ctx, before)
	require.NoError(t, err)
	next, _, _, err := ValidateSchemaJSON(odm_model.SchemaObjectProduct, after)
	require.NoError(t, err)
	require.True(t, original.Field("choice").HasOption("second"))
	require.False(t, next.Field("choice").HasOption("second"))
	require.False(t, next.Field("multiple").HasOption("second"))
}
