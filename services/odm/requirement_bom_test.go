// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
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

const processTestTemplateBOM = `{
  "name": "物料询价",
  "items": [
    {"key": "bom_quote", "title": "物料询价", "task_type": "work", "suggested_role": "采购", "due_offset_days": 5}
  ]
}`

// TestProcessGenerateSplitsByMaterial covers T09 after t114u: three
// configuration versions of the lead's product each use the same five
// materials; choosing all fifteen BOM lines gives five inquiry tasks, one
// per material, each listing its three lines and referring to a new
// processing inquiry. Another requirement's task of the same material
// refers to the same inquiry, and a task completes only after the inquiry
// is completed with an effective unit price.
func TestProcessGenerateSplitsByMaterial(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	publishTaskTestSchema(t, env.taskTestEnv, schemaFillBOMJSON)
	publishProcessTestTemplate(t, env, processTestTemplateBOM)
	lead := createFillTestLead(t, env, "询价线索", "", env.Version.ID)
	require.Equal(t, env.Product.ID, lead.ProductID)

	versions := []*odm_model.ProductVersion{
		env.Version,
		insertTestVersionAndTeam(t, env.Product.ID, env.Doer.ID, env.User2.ID, "v1-b"),
		insertTestVersionAndTeam(t, env.Product.ID, env.Doer.ID, env.User2.ID, "v1-c"),
	}
	materials := make([]*odm_model.Material, 0, 5)
	for mi := 1; mi <= 5; mi++ {
		material := &odm_model.Material{
			MaterialCode: fmt.Sprintf("T09-M-%d", mi), MaterialName: fmt.Sprintf("物料%d", mi),
			Unit: "个", Status: "enabled", InquiryStatus: odm_model.MaterialInquiryPending, Currency: "CNY",
		}
		_, err := db.GetEngine(ctx).Insert(material)
		require.NoError(t, err)
		materials = append(materials, material)
	}
	bomIDs := make([]int64, 0, 15)
	firstVersionOf := map[int64]int64{}
	for _, version := range versions {
		for _, material := range materials {
			line := &odm_model.BOM{ProductVersionID: version.ID, MaterialID: material.ID, Quantity: "2", Unit: "个"}
			_, err := db.GetEngine(ctx).Insert(line)
			require.NoError(t, err)
			bomIDs = append(bomIDs, line.ID)
			if _, ok := firstVersionOf[material.ID]; !ok {
				firstVersionOf[material.ID] = version.ID
			}
		}
	}

	// A line of another product cannot be chosen under this lead.
	other := &odm_model.BOM{ProductVersionID: env.Version2.ID, MaterialID: materials[0].ID, Quantity: "1", Unit: "个"}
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
		assert.Zero(t, row.InquiryID)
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
	require.Len(t, tasks, 5, "one inquiry task per material")
	byMaterial := map[int64]bool{}
	names := map[int64]string{}
	for _, material := range materials {
		names[material.ID] = material.MaterialName
	}
	for _, task := range tasks {
		require.Equal(t, FillObjectMaterial, task.SourceObject)
		require.NotEmpty(t, names[task.SourceID])
		assert.False(t, byMaterial[task.SourceID], "a material is not split twice")
		byMaterial[task.SourceID] = true
		assert.Equal(t, "物料询价-"+names[task.SourceID], task.TaskTitle)
		assert.Equal(t, task.SourceID, extNumber(t, task.ExtJSON, "material_id"))
		assert.Equal(t, firstVersionOf[task.SourceID], extNumber(t, task.ExtJSON, "version_id"), "single-value fields take the line with the lowest BOM ID")
		assert.NotEmpty(t, decodeRequirementExt(task.ExtJSON)["quantity"])
		assert.Equal(t, odm_model.ProjectTaskStatusPlanned, task.TaskStatus)
		view := GetTaskSourceMaterial(ctx, env.Doer, task.ProjectTask)
		require.NotNil(t, view)
		assert.Equal(t, task.SourceID, view.MaterialID)
		assert.Len(t, view.Lines, 3, "the task lists every chosen line of its material")
		require.NotZero(t, task.MaterialInquiryID, "generation links an inquiry")
		require.NotNil(t, view.Inquiry)
		assert.Equal(t, task.SourceID, view.Inquiry.MaterialID)
		assert.Equal(t, odm_model.MaterialInquiryProcessing, view.Inquiry.Status)
	}
	material, err := odm_model.GetMaterialByID(ctx, materials[0].ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.MaterialInquiryProcessing, material.InquiryStatus, "the material follows its inquiry")
	firstTask := findMaterialTask(t, tasks, materials[0].ID)

	// Another requirement may quote the same material: the row is not
	// blocked, shows the inquiry it will refer to, and its task refers to it.
	options, err = ListLeadInquiryBOM(ctx, env.Doer, lead, nil, true)
	require.NoError(t, err)
	for _, row := range options.Rows {
		assert.NotZero(t, row.InquiryID)
		assert.False(t, row.Checked, "materials being quoted are not preselected")
	}
	second, err := CreateRequirement(ctx, RequirementInput{
		OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID, Title: "再次询价", RequirementTypeID: env.Category.ID,
		LeadID: lead.ID, BOMIDs: []int64{bomIDs[0]}, Process: processSelectionFor(t, env),
	})
	require.NoError(t, err)
	secondTasks, err := ListRequirementTasks(ctx, env.Doer, second)
	require.NoError(t, err)
	require.Len(t, secondTasks, 1)
	assert.Equal(t, firstTask.MaterialInquiryID, secondTasks[0].MaterialInquiryID, "both tasks refer to the same inquiry")
	count, err := db.GetEngine(ctx).Where("material_id = ? AND status = ?", materials[0].ID, odm_model.MaterialInquiryProcessing).Count(new(odm_model.MaterialInquiry))
	require.NoError(t, err)
	assert.EqualValues(t, 1, count)

	// The standalone entry cannot open a second processing inquiry.
	supplier := &odm_model.Supplier{SupplierCode: "T09-S-1", SupplierName: "供应商甲", Status: "enabled"}
	_, err = db.GetEngine(ctx).Insert(supplier)
	require.NoError(t, err)
	_, err = CreateMaterialInquiries(ctx, env.Doer, []MaterialInquiryInput{{MaterialID: materials[0].ID, Subject: "重复", SupplierIDs: []int64{supplier.ID}}}, nil)
	require.ErrorContains(t, err, "已有进行中的询价单")

	// The task completes only after the inquiry has an effective price and
	// is completed.
	_, err = db.GetEngine(ctx).ID(firstTask.ID).Cols("task_status").Update(&odm_model.ProjectTask{TaskStatus: odm_model.ProjectTaskStatusPending})
	require.NoError(t, err)
	require.ErrorContains(t, CompleteProjectTaskBy(ctx, nil, firstTask.ID), "尚未完成或未选定有效单价")
	inquiryID := firstTask.MaterialInquiryID
	require.NoError(t, AddInquirySupplier(ctx, env.Doer, inquiryID, supplier.ID))
	require.ErrorContains(t, ChangeInquiryStatus(ctx, env.Doer, inquiryID, odm_model.MaterialInquiryCompleted), "请先选定有效单价")
	require.NoError(t, RecordMaterialQuote(ctx, env.Doer, inquiryID, supplier.ID, MaterialQuoteInput{Price: "1.5", Currency: "CNY", QuoteDate: "2026-11-27"}, nil))
	inquiry, err := GetMaterialInquiry(ctx, env.Doer, inquiryID)
	require.NoError(t, err)
	require.Len(t, inquiry.Latest, 1)
	require.NoError(t, SetInquiryEffectiveQuote(ctx, env.Doer, inquiryID, inquiry.Latest[0].ID))
	require.NoError(t, ChangeInquiryStatus(ctx, env.Doer, inquiryID, odm_model.MaterialInquiryCompleted))
	material, err = odm_model.GetMaterialByID(ctx, materials[0].ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.MaterialInquiryCompleted, material.InquiryStatus)
	require.NoError(t, CompleteProjectTaskBy(ctx, nil, firstTask.ID))
	// Completing the inquiry does not complete the other referring task.
	otherTask, err := GetProjectTaskByID(ctx, secondTasks[0].ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.ProjectTaskStatusPlanned, otherTask.TaskStatus)
}

func findMaterialTask(t *testing.T, tasks []*RequirementTaskItem, materialID int64) *RequirementTaskItem {
	t.Helper()
	for _, task := range tasks {
		if task.SourceID == materialID {
			return task
		}
	}
	t.Fatalf("no task for material %d", materialID)
	return nil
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
