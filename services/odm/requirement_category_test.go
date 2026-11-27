// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/url"
	"testing"

	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// requirementCategoryTestSchema is test data only, not a business category.
const requirementCategoryTestSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": ["sample_qty"],
  "properties": {
    "sample_qty": {"title": "数量", "x-control": "number", "type": "integer", "minimum": 1},
    "sample_pick": {"title": "选择", "x-control": "select", "type": "string", "enum": ["a", "b"], "x-enum-labels": ["甲", "乙"]}
  }
}`

func publishRequirementTestSchema(t *testing.T, env *taskTestEnv, categoryID int64, raw string) int {
	t.Helper()
	ctx := t.Context()
	draft, err := CreateSchemaDraft(ctx, env.Doer, odm_model.SchemaObjectRequirement, categoryID, 0)
	require.NoError(t, err)
	require.NoError(t, SaveSchemaDraft(ctx, env.Doer, odm_model.SchemaObjectRequirement, categoryID, draft.Version, raw, ""))
	_, err = PublishSchemaVersion(ctx, env.Doer, odm_model.SchemaObjectRequirement, categoryID, draft.Version, true)
	require.NoError(t, err)
	return draft.Version
}

func TestRequirementCategorySchemaVersionAndExt(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	require.NoError(t, SaveRequirementTypeWithCode(ctx, 0, "t03_sample", "T03测试分类", "", "enabled", 0))
	category, err := odm_model.GetRequirementTypeByCode(ctx, "t03_sample")
	require.NoError(t, err)
	customer := &odm_model.Customer{CustomerCode: "T03-REQ-C", CustomerName: "T03客户", Status: "enabled"}
	require.NoError(t, odm_model.CreateCustomer(ctx, customer))
	base := RequirementInput{CustomerID: customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID, Title: "T03需求", RequirementTypeID: category.ID,
		LeadID: insertTestOwnerLead(t, customer.ID, env.Doer.ID)}

	// Without an active schema the record has no extension fields.
	plain, err := CreateRequirement(ctx, base)
	require.NoError(t, err)
	assert.Equal(t, category.ID, plain.RequirementTypeID)
	assert.Equal(t, "T03测试分类", plain.RequirementType)
	assert.Equal(t, 0, plain.SchemaVersion)
	assert.Equal(t, odm_model.RequirementPriorityNormal, plain.Priority)
	withExt := base
	withExt.ExtValues = map[string]any{"sample_qty": 2}
	_, err = CreateRequirement(ctx, withExt)
	require.Error(t, err)

	version := publishRequirementTestSchema(t, env, category.ID, requirementCategoryTestSchema)

	missing := base
	missing.ExtForm = url.Values{}
	_, err = CreateRequirement(ctx, missing)
	var fieldErrs FieldErrors
	require.ErrorAs(t, err, &fieldErrs)
	assert.Contains(t, fieldErrs, "sample_qty")

	foreign := base
	foreign.ExtForm = url.Values{"ext.999999.sample_qty": {"3"}}
	_, err = CreateRequirement(ctx, foreign)
	require.Error(t, err)

	good := base
	good.Priority = odm_model.RequirementPriorityHigh
	good.ExpectedCompletionDate = "2026-12-31"
	good.ExtForm = url.Values{RequirementExtPrefix(category.ID) + "sample_qty": {"3"}, RequirementExtPrefix(category.ID) + "sample_pick": {"b"}}
	item, err := CreateRequirement(ctx, good)
	require.NoError(t, err)
	assert.Equal(t, version, item.SchemaVersion)
	assert.JSONEq(t, `{"sample_qty":3,"sample_pick":"b"}`, item.ExtJSON)
	assert.Equal(t, "2026-12-31", item.ExpectedCompletionDate())

	view := RequirementExtForDisplay(ctx, item)
	require.Empty(t, view.Error)
	require.Len(t, view.Fields, 2)
	assert.Equal(t, "乙", view.Fields[1].Value)

	// A newer active version does not change the existing record.
	next := publishRequirementTestSchema(t, env, category.ID, `{"type":"object","additionalProperties":false,"properties":{"sample_note":{"title":"备注","x-control":"text","type":"string"}}}`)
	require.Greater(t, next, version)
	update := RequirementInput{OwnerID: env.Doer.ID, Title: "T03需求-改", ExtForm: url.Values{RequirementExtPrefix(category.ID) + "sample_qty": {"5"}}}
	require.NoError(t, UpdateRequirement(ctx, env.Doer, item.ID, update))
	saved, err := odm_model.GetProjectRequirementByID(ctx, item.ID)
	require.NoError(t, err)
	assert.Equal(t, version, saved.SchemaVersion)
	assert.JSONEq(t, `{"sample_qty":5}`, saved.ExtJSON)
	assert.Equal(t, odm_model.RequirementPriorityHigh, saved.Priority, "empty priority keeps the stored value")
	assert.Equal(t, env.Doer.ID, saved.UpdatedBy)

	// The category cannot change after creation.
	require.NoError(t, SaveRequirementTypeWithCode(ctx, 0, "t03_other", "T03其他分类", "", "enabled", 0))
	other, err := odm_model.GetRequirementTypeByCode(ctx, "t03_other")
	require.NoError(t, err)
	require.Error(t, UpdateRequirement(ctx, env.Doer, item.ID, RequirementInput{OwnerID: env.Doer.ID, Title: "x", RequirementTypeID: other.ID}))

	// A configured active version that cannot be loaded is an error, never
	// treated as "no schema".
	require.NoError(t, setCategoryActiveVersion(ctx, odm_model.SchemaObjectRequirement, category.ID, 99))
	_, err = CreateRequirement(ctx, base)
	require.Error(t, err)

	changes, err := ListRequirementChanges(ctx, item.ID, 20)
	require.NoError(t, err)
	require.NotEmpty(t, changes)
	assert.Equal(t, "修改", changes[0].Operation)
	assert.Contains(t, changes[0].Fields, "分类扩展字段")
}
