// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"strings"
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const schemaFillBOMJSON = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["material_id"],
  "properties": {
    "material_id": {
      "title": "物料", "x-control": "number", "type": "integer",
      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.bom.material.id"}
    },
    "version_id": {
      "title": "配置版本", "x-control": "number", "type": "integer",
      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.bom.product_version.id"}
    },
    "quantity": {
      "title": "用量", "x-control": "text", "type": "string",
      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.bom.quantity"}
    }
  }
}`

// TestProcessGenerateSplitsByBOMLines covers T09: three configuration
// versions of the lead's product with five BOM lines each give fifteen tasks
// per BOM-split template item under one requirement; every task keeps its
// own source line and reads its defaults from it.
func TestProcessGenerateSplitsByBOMLines(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	publishTaskTestSchema(t, env.taskTestEnv, schemaFillBOMJSON)
	lead := createFillTestLead(t, env, "询价线索", "", env.Version.ID)
	require.Equal(t, env.Product.ID, lead.ProductID)

	versions := []*odm_model.ProductVersion{
		env.Version,
		insertTestVersionAndTeam(t, env.Product.ID, env.Doer.ID, env.User2.ID, "v1-b"),
		insertTestVersionAndTeam(t, env.Product.ID, env.Doer.ID, env.User2.ID, "v1-c"),
	}
	bomIDs := make([]int64, 0, 15)
	materialOf := map[int64]*odm_model.Material{}
	versionOf := map[int64]int64{}
	for vi, version := range versions {
		for mi := 1; mi <= 5; mi++ {
			material := &odm_model.Material{
				MaterialCode: fmt.Sprintf("T09-M-%d-%d", vi, mi), MaterialName: fmt.Sprintf("物料%d-%d", vi, mi),
				Unit: "个", Status: "enabled", InquiryStatus: odm_model.MaterialInquiryPending, Currency: "CNY",
			}
			_, err := db.GetEngine(ctx).Insert(material)
			require.NoError(t, err)
			line := &odm_model.BOM{ProductVersionID: version.ID, MaterialID: material.ID, Quantity: "2", Unit: "个"}
			_, err = db.GetEngine(ctx).Insert(line)
			require.NoError(t, err)
			bomIDs = append(bomIDs, line.ID)
			materialOf[line.ID] = material
			versionOf[line.ID] = version.ID
		}
	}

	// A line of another product cannot be chosen under this lead.
	other := &odm_model.BOM{ProductVersionID: env.Version2.ID, MaterialID: materialOf[bomIDs[0]].ID, Quantity: "1", Unit: "个"}
	_, err := db.GetEngine(ctx).Insert(other)
	require.NoError(t, err)
	_, err = CreateRequirement(ctx, RequirementInput{
		OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID, Title: "越界明细", RequirementTypeID: env.Category.ID,
		LeadID: lead.ID, BOMIDs: []int64{other.ID},
	})
	require.ErrorContains(t, err, "不属于所属线索绑定的产品仓库")

	options, err := ListLeadInquiryBOM(ctx, env.Doer, lead, nil, true)
	require.NoError(t, err)
	require.Len(t, options.Rows, 15)
	for _, row := range options.Rows {
		assert.True(t, row.Checked, "pending materials are preselected from the inquiry entry")
	}

	requirement, err := CreateRequirement(ctx, RequirementInput{
		OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID, Title: "BOM 询价", RequirementTypeID: env.Category.ID,
		LeadID: lead.ID, BOMIDs: bomIDs, Process: processSelectionFor(t, env),
	})
	require.NoError(t, err)
	saved, err := odm_model.ListRequirementBOMs(ctx, requirement.ID)
	require.NoError(t, err)
	require.Len(t, saved, 15)

	tasks, err := ListRequirementTasks(ctx, env.Doer, requirement)
	require.NoError(t, err)
	perItem := map[string]int{}
	seen := map[string]bool{}
	for _, task := range tasks {
		require.Equal(t, FillObjectBOM, task.SourceObject)
		material := materialOf[task.SourceID]
		require.NotNil(t, material, "every task points to one chosen BOM line")
		key := fmt.Sprintf("%s:%d", task.ProcessItemKey, task.SourceID)
		assert.False(t, seen[key], "one task per item and line")
		seen[key] = true
		perItem[task.ProcessItemKey]++
		assert.Equal(t, material.ID, extNumber(t, task.ExtJSON, "material_id"))
		assert.Equal(t, versionOf[task.SourceID], extNumber(t, task.ExtJSON, "version_id"))
		assert.NotEmpty(t, decodeRequirementExt(task.ExtJSON)["quantity"])
		assert.True(t, strings.HasSuffix(task.TaskTitle, "-"+material.MaterialName), task.TaskTitle)
		assert.Equal(t, odm_model.ProjectTaskStatusPlanned, task.TaskStatus)
		view := GetTaskSourceBOM(ctx, env.Doer, task.ProjectTask)
		require.NotNil(t, view)
		assert.Equal(t, material.ID, view.MaterialID)
		assert.Equal(t, versionOf[task.SourceID], view.VersionID)
		assert.False(t, view.Removed)
	}
	require.Len(t, perItem, 2)
	for key, count := range perItem {
		assert.Equal(t, 15, count, key)
	}
}

// TestRequirementBOMPathCatalog keeps requirement.lead.product_version as the
// single legacy version path and registers the BOM paths as a many source.
func TestRequirementBOMPathCatalog(t *testing.T) {
	legacy, err := parseSchemaFillPath("requirement.lead.product_version.id")
	require.NoError(t, err)
	assert.Equal(t, "requirement.lead", legacy.ManyAt)
	for _, path := range []string{"requirement.bom.id", "requirement.bom.material.material_name", "requirement.bom.product_version.version_code", "requirement.bom.quantity"} {
		parsed, err := parseSchemaFillPath(path)
		require.NoError(t, err, path)
		assert.Equal(t, "requirement.bom", parsed.ManyAt, path)
	}
	_, err = commonManyFillPrefix([]string{"requirement.lead.id", "requirement.bom.material.id"})
	require.Error(t, err, "lead and BOM sources are unrelated collections")
	assert.Equal(t, "物料询价-PET 瓶", joinProcessSourceTaskTitle("物料询价", "PET 瓶"))
}
