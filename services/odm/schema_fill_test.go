// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const schemaFillFixedJSON = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["inquiry_type"],
  "properties": {
    "inquiry_type": {
      "title": "询价类型", "x-control": "select", "type": "string",
      "enum": ["first", "again"], "x-enum-labels": ["首次询价", "重新询价"],
      "x-auto-fill": true, "x-fill-source": {"type": "fixed", "value": "first"}
    },
    "default_qty": {
      "title": "默认数量", "x-control": "number", "type": "integer",
      "x-auto-fill": true, "x-fill-source": {"type": "fixed", "value": 0}
    },
    "default_flag": {
      "title": "默认开关", "x-control": "boolean", "type": "boolean",
      "x-auto-fill": true, "x-fill-source": {"type": "fixed", "value": false}
    },
    "note": {"title": "备注", "x-control": "text", "type": "string"}
  }
}`

const schemaFillLeadJSON = `{
  "type": "object",
  "additionalProperties": false,
  "required": ["source_lead_id"],
  "properties": {
    "source_lead_id": {
      "title": "来源线索", "x-control": "number", "type": "integer",
      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.lead.id"}
    },
    "source_lead_name": {
      "title": "线索名称", "x-control": "text", "type": "string",
      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.lead.name"}
    },
    "source_version_id": {
      "title": "产品版本", "x-control": "number", "type": "integer",
      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.lead.product_version.id"}
    }
  }
}`

const schemaFillOptionalLeadJSON = `{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "source_lead_id": {
      "title": "来源线索", "x-control": "number", "type": "integer",
      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.lead.id"}
    }
  }
}`

func TestParseSchemaFillRules(t *testing.T) {
	doc := mustParseTestSchema(t, schemaFillFixedJSON)
	require.True(t, doc.Field("inquiry_type").AutoFill)
	assert.Equal(t, SchemaFillFixed, doc.Field("inquiry_type").FillType)
	assert.Equal(t, "first", doc.Field("inquiry_type").FillValue)
	assert.Equal(t, int64(0), doc.Field("default_qty").FillValue)
	assert.Equal(t, false, doc.Field("default_flag").FillValue)
	assert.False(t, doc.Field("note").AutoFill)

	doc = mustParseTestSchema(t, schemaFillLeadJSON)
	assert.Equal(t, SchemaFillRelation, doc.Field("source_lead_id").FillType)
	assert.Equal(t, "requirement.lead.id", doc.Field("source_lead_id").FillPath)

	cases := map[string]string{
		"unknown path":        `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"number","type":"integer","x-auto-fill":true,"x-fill-source":{"type":"relation","path":"requirement.unknown.id"}}}}`,
		"type mismatch":       `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"number","type":"integer","x-auto-fill":true,"x-fill-source":{"type":"relation","path":"requirement.lead.name"}}}}`,
		"auto fill no source": `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"text","type":"string","x-auto-fill":true}}}`,
		"source without flag": `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"text","type":"string","x-fill-source":{"type":"fixed","value":"a"}}}}`,
		"multi select path":   `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"multi_select","type":"array","items":{"type":"string","enum":["a"]},"uniqueItems":true,"x-auto-fill":true,"x-fill-source":{"type":"relation","path":"requirement.lead.name"}}}}`,
		"fixed not in enum":   `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"select","type":"string","enum":["a"],"x-auto-fill":true,"x-fill-source":{"type":"fixed","value":"b"}}}}`,
		"path without start":  `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"number","type":"integer","x-auto-fill":true,"x-fill-source":{"type":"relation","path":"lead.id"}}}}`,
		"empty fixed":         `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"text","type":"string","x-auto-fill":true,"x-fill-source":{"type":"fixed","value":""}}}}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseSchemaDocument([]byte(raw))
			require.Error(t, err, name)
		})
	}
}

func TestCommonManyFillPrefix(t *testing.T) {
	prefix, err := commonManyFillPrefix([]string{"requirement.id", "requirement.customer.customer_code"})
	require.NoError(t, err)
	assert.Empty(t, prefix)

	prefix, err = commonManyFillPrefix([]string{"requirement.lead.id", "requirement.lead.product_version.id"})
	require.NoError(t, err)
	assert.Equal(t, "requirement.lead", prefix)
}

func TestApplySchemaDefaultsKeepsFilledValues(t *testing.T) {
	doc := mustParseTestSchema(t, schemaFillFixedJSON)
	values := map[string]any{"inquiry_type": "again", "default_qty": int64(0), "default_flag": false, "note": "手工"}
	require.NoError(t, ApplySchemaDefaults(t.Context(), nil, doc, values))
	assert.Equal(t, "again", values["inquiry_type"], "user values are not overwritten")
	assert.Equal(t, int64(0), values["default_qty"], "numeric zero is already filled")
	assert.Equal(t, false, values["default_flag"], "boolean false is already filled")
	assert.Equal(t, "手工", values["note"])

	empty := map[string]any{}
	require.NoError(t, ApplySchemaDefaults(t.Context(), nil, doc, empty))
	assert.Equal(t, "first", empty["inquiry_type"])
	assert.Equal(t, int64(0), empty["default_qty"])
	assert.Equal(t, false, empty["default_flag"])
	_, hasNote := empty["note"]
	assert.False(t, hasNote)
}

func TestJoinProcessSourceTaskTitle(t *testing.T) {
	assert.Equal(t, "询价任务-物料A", joinProcessSourceTaskTitle("询价任务", "物料A"))
	assert.Equal(t, "询价任务", joinProcessSourceTaskTitle("询价任务", ""))
	assert.Equal(t, "线索甲", fillSourceFallback("线索甲", "LEAD-1", 9))
	assert.Equal(t, "LEAD-1", fillSourceFallback("  ", "LEAD-1", 9))
	assert.Equal(t, "9", fillSourceFallback("", "", 9))
	assert.Equal(t, "9", fillSourceDisplayName(t.Context(), "unknown", 9), "unknown objects fall back to the id")

	longBase := strings.Repeat("询", projectTaskTitleMaxRunes)
	got := joinProcessSourceTaskTitle(longBase, "物料A")
	assert.Equal(t, projectTaskTitleMaxRunes, utf8.RuneCountInString(got))
	assert.Equal(t, strings.Repeat("询", projectTaskTitleMaxRunes-2)+"-物", got, "the template title is clipped so the separator and the start of the source name still fit")
}

func TestProcessSourceTaskTitleKeepsUnsplitTitle(t *testing.T) {
	assert.Equal(t, "确认包材规格", processSourceTaskTitle(t.Context(), "确认包材规格", SchemaFillSourceRef{}))
}

func publishTaskTestSchema(t *testing.T, env *taskTestEnv, raw string) int {
	t.Helper()
	ctx := t.Context()
	work, err := odm_model.GetTaskTypeByCode(ctx, odm_model.ProjectTaskTypeWork)
	require.NoError(t, err)
	require.NotNil(t, work)
	draft, err := CreateSchemaDraft(ctx, env.Doer, odm_model.SchemaObjectTask, work.ID, 0)
	require.NoError(t, err)
	require.NoError(t, SaveSchemaDraft(ctx, env.Doer, odm_model.SchemaObjectTask, work.ID, draft.Version, raw, ""))
	_, err = PublishSchemaVersion(ctx, env.Doer, odm_model.SchemaObjectTask, work.ID, draft.Version, true)
	require.NoError(t, err)
	return draft.Version
}

func ensureProjectCustomer(t *testing.T, project *odm_model.Project, customerID int64) {
	t.Helper()
	if project.CustomerID == customerID {
		return
	}
	project.CustomerID = customerID
	_, err := db.GetEngine(t.Context()).ID(project.ID).Cols("customer_id").Update(project)
	require.NoError(t, err)
}

func createFillTestLead(t *testing.T, env *processTestEnv, name, spec string, versionID int64) *odm_model.Lead {
	t.Helper()
	ensureProjectCustomer(t, env.Project, env.Customer.ID)
	lead, err := CreateLead(t.Context(), env.Doer, LeadInput{
		Name: name, CustomerID: env.Customer.ID, ProjectID: env.Project.ID,
		ProductVersionID: versionID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
		CapacitySpec: spec,
	})
	require.NoError(t, err)
	require.NotNil(t, lead)
	return lead
}

func processSelectionFor(t *testing.T, env *processTestEnv) *RequirementProcessSelection {
	t.Helper()
	tpl, err := odm_model.GetActiveRequirementProcessTemplate(t.Context(), env.Category.ID)
	require.NoError(t, err)
	require.NotNil(t, tpl)
	cfg, err := ParseProcessTemplateConfig(tpl.ConfigJSON)
	require.NoError(t, err)
	form := url.Values{ProcessFormTemplate: {itoa64(tpl.ID)}}
	for _, item := range cfg.Items {
		form.Add(ProcessFormKeys, item.Key)
		form.Set("process.include."+item.Key, "1")
	}
	sel := ReadRequirementProcessSelection(form)
	require.NotNil(t, sel)
	return sel
}

func extNumber(t *testing.T, raw, key string) int64 {
	t.Helper()
	values := decodeRequirementExt(raw)
	switch v := values[key].(type) {
	case int64:
		return v
	case float64:
		return int64(v)
	default:
		t.Fatalf("ext field %s is %T", key, values[key])
		return 0
	}
}

func TestSchemaFillFromLeadOnRequirementCreate(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	lead := createFillTestLead(t, env, "登记线索", "300g 白卡", env.Version.ID)
	reqSchema := `{
	  "type": "object",
	  "additionalProperties": false,
	  "required": ["lead_name"],
	  "properties": {
	    "packaging_spec": {"title": "包材规格", "x-control": "text", "type": "string", "maxLength": 200},
	    "lead_name": {
	      "title": "线索名称", "x-control": "text", "type": "string",
	      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.lead.name"}
	    },
	    "inquiry_type": {
	      "title": "询价类型", "x-control": "select", "type": "string",
	      "enum": ["first", "again"], "x-enum-labels": ["首次询价", "重新询价"],
	      "x-auto-fill": true, "x-fill-source": {"type": "fixed", "value": "first"}
	    }
	  }
	}`
	publishRequirementTestSchema(t, env.taskTestEnv, env.Category.ID, reqSchema)

	requirement, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
		Title: "从线索登记", RequirementTypeID: env.Category.ID, LeadID: lead.ID,
		Process: processSelectionFor(t, env),
	})
	require.NoError(t, err)
	assert.Equal(t, lead.CustomerID, requirement.CustomerID)
	assert.Equal(t, lead.ProjectID, requirement.ProjectID)
	assert.Equal(t, lead.ProductVersionID, requirement.ProductVersionID)
	values := decodeRequirementExt(requirement.ExtJSON)
	assert.Equal(t, "登记线索", values["lead_name"])
	assert.Equal(t, "first", values["inquiry_type"])
	link, err := odm_model.GetRequirementLead(ctx, requirement.ID, lead.ID)
	require.NoError(t, err)
	require.NotNil(t, link, "the lead is linked in the same create transaction")
}

func TestSchemaFillDoesNotOverridePostedRequirementValue(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	lead := createFillTestLead(t, env, "登记线索", "", env.Version.ID)
	reqSchema := `{
	  "type": "object",
	  "additionalProperties": false,
	  "properties": {
	    "lead_name": {
	      "title": "线索名称", "x-control": "text", "type": "string",
	      "x-auto-fill": true, "x-fill-source": {"type": "relation", "path": "requirement.lead.name"}
	    }
	  }
	}`
	publishRequirementTestSchema(t, env.taskTestEnv, env.Category.ID, reqSchema)
	requirement, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
		Title: "手工覆盖", RequirementTypeID: env.Category.ID, LeadID: lead.ID,
		ExtForm: url.Values{RequirementExtPrefix(env.Category.ID) + "lead_name": {"手工名称"}},
	})
	require.NoError(t, err)
	assert.Equal(t, "手工名称", decodeRequirementExt(requirement.ExtJSON)["lead_name"])
}

func TestProcessGenerateSplitsByLeadSources(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	publishTaskTestSchema(t, env.taskTestEnv, schemaFillLeadJSON)
	lead1 := createFillTestLead(t, env, "线索甲", "规格甲", env.Version.ID)
	// One customer has one effective lead per product (§24.7); the other
	// leads follow brand-new products without a repository.
	lead2 := createFillTestLead(t, env, "线索乙", "规格乙", 0)
	lead3 := createFillTestLead(t, env, "线索丙", "规格丙", 0)

	// One lead at the registration entry produces one task per template item.
	one, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
		Title: "一条来源", RequirementTypeID: env.Category.ID, LeadID: lead1.ID,
		Process: processSelectionFor(t, env),
	})
	require.NoError(t, err)
	oneTasks, err := ListRequirementTasks(ctx, env.Doer, one)
	require.NoError(t, err)
	require.Len(t, oneTasks, 2, "one source record still yields one task per template item")
	oneTitles := make([]string, 0, len(oneTasks))
	for _, task := range oneTasks {
		oneTitles = append(oneTitles, task.TaskTitle)
		assert.Equal(t, FillObjectLead, task.SourceObject)
		assert.Equal(t, lead1.ID, task.SourceID)
		assert.Equal(t, lead1.ID, task.LeadID)
		assert.Equal(t, lead1.ID, extNumber(t, task.ExtJSON, "source_lead_id"))
		assert.Equal(t, "线索甲", decodeRequirementExt(task.ExtJSON)["source_lead_name"])
		assert.Equal(t, env.Version.ID, extNumber(t, task.ExtJSON, "source_version_id"))
	}
	assert.ElementsMatch(t, []string{"确认包材规格-线索甲", "联系供应商询价-线索甲"}, oneTitles, "a single matched many-source still appends the source name")

	// A historical requirement linked to three leads (before §24.7 single
	// ownership) still produces three tasks per template item. New links are
	// refused, so the history is written directly.
	requirement, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
		Title: "三条来源", RequirementTypeID: env.Category.ID, LeadID: lead1.ID,
	})
	require.NoError(t, err)
	require.ErrorContains(t, LinkRequirementToLead(ctx, env.Doer, requirement.ID, lead2.ID), "只归属一条线索")
	for _, lead := range []*odm_model.Lead{lead2, lead3} {
		_, err := odm_model.InsertRequirementLead(ctx, requirement.ID, lead.ID, env.Doer.ID)
		require.NoError(t, err)
	}
	require.NoError(t, db.WithTx(ctx, func(ctx context.Context) error {
		return generateRequirementProcess(ctx, env.Doer, requirement, processSelectionFor(t, env))
	}))
	tasks, err := ListRequirementTasks(ctx, env.Doer, requirement)
	require.NoError(t, err)
	require.Len(t, tasks, 6, "two template items times three source records")
	byLead := map[int64]int{}
	titles := make([]string, 0, len(tasks))
	for _, task := range tasks {
		titles = append(titles, task.TaskTitle)
		assert.Equal(t, FillObjectLead, task.SourceObject)
		byLead[task.SourceID]++
		assert.Equal(t, task.SourceID, extNumber(t, task.ExtJSON, "source_lead_id"))
		assert.Equal(t, task.SourceID, task.LeadID)
	}
	assert.ElementsMatch(t, []string{
		"确认包材规格-线索甲", "联系供应商询价-线索甲",
		"确认包材规格-线索乙", "联系供应商询价-线索乙",
		"确认包材规格-线索丙", "联系供应商询价-线索丙",
	}, titles, "split titles only include the source object that caused the split")
	assert.Equal(t, 2, byLead[lead1.ID])
	assert.Equal(t, 2, byLead[lead2.ID])
	assert.Equal(t, 2, byLead[lead3.ID])
	names := map[string]bool{}
	for _, task := range tasks {
		if name, ok := decodeRequirementExt(task.ExtJSON)["source_lead_name"].(string); ok {
			names[name] = true
		}
	}
	assert.True(t, names["线索甲"] && names["线索乙"] && names["线索丙"], "each task reads its own source")

	// Linking the same lead in the context and in the table still yields one source.
	fill := &SchemaFillContext{Doer: env.Doer, Requirement: requirement, Lead: lead1}
	sources, err := ResolveSchemaFillSources(ctx, fill, mustParseTestSchema(t, schemaFillLeadJSON))
	require.NoError(t, err)
	ids := map[int64]bool{}
	for _, source := range sources {
		ids[source.ID] = true
		assert.Equal(t, FillObjectLead, source.Object)
	}
	assert.Len(t, ids, 3, "the same lead is not counted twice")
}

func TestProcessGenerateRequiredAndOptionalSources(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	publishTaskTestSchema(t, env.taskTestEnv, schemaFillLeadJSON)
	// A new requirement always has its lead (§24.7), so a missing source
	// is only possible on a historical requirement without a lead.
	_, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
		Title: "必填缺来源", RequirementTypeID: env.Category.ID,
		Process: processSelectionFor(t, env),
	})
	require.ErrorContains(t, err, "必须归属一条线索")
	legacy := insertTestLegacyRequirement(t, env.Customer.ID, env.Category.ID, env.Doer.ID, "REQ-FILL-LEGACY-1")
	err = db.WithTx(ctx, func(ctx context.Context) error {
		return generateRequirementProcess(ctx, env.Doer, legacy, processSelectionFor(t, env))
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "来源线索")
	assert.Contains(t, err.Error(), "缺少可用的来源")

	env2 := setupProcessTestEnv(t)
	publishTaskTestSchema(t, env2.taskTestEnv, schemaFillOptionalLeadJSON)
	requirement := insertTestLegacyRequirement(t, env2.Customer.ID, env2.Category.ID, env2.Doer.ID, "REQ-FILL-LEGACY-2")
	require.NoError(t, db.WithTx(ctx, func(ctx context.Context) error {
		return generateRequirementProcess(ctx, env2.Doer, requirement, processSelectionFor(t, env2))
	}))
	tasks, err := ListRequirementTasks(ctx, env2.Doer, requirement)
	require.NoError(t, err)
	assert.Empty(t, tasks, "optional many-relation with no source does not generate the item")
}

func TestSchemaFillRejectsUnreadableLead(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	lead := createFillTestLead(t, env, "无权线索", "", env.Version.ID)
	requirement, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
		Title: "权限", RequirementTypeID: env.Category.ID, LeadID: lead.ID,
	})
	require.NoError(t, err)
	doc := mustParseTestSchema(t, schemaFillLeadJSON)
	fill := &SchemaFillContext{Requirement: requirement, Lead: lead}
	_, err = ResolveSchemaFillSources(ctx, fill, doc)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "无权")
}

func TestSchemaFillInvalidLead(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	requirement, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
		Title: "无效线索", RequirementTypeID: env.Category.ID,
		LeadID: insertTestOwnerLead(t, env.Customer.ID, env.Doer.ID),
	})
	require.NoError(t, err)
	doc := mustParseTestSchema(t, schemaFillLeadJSON)
	fill := &SchemaFillContext{Doer: env.Doer, Requirement: requirement, Pinned: &SchemaFillSourceRef{Object: FillObjectLead, ID: 999999}}
	_, err = ResolveSchemaFillSources(ctx, fill, doc)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "来源线索无效")
}

func TestSchemaFillFixedOnTaskCreate(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	publishTaskTestSchema(t, env.taskTestEnv, schemaFillFixedJSON)
	requirement, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
		Title: "任务默认值", RequirementTypeID: env.Category.ID,
		LeadID: insertTestOwnerLead(t, env.Customer.ID, env.Doer.ID),
	})
	require.NoError(t, err)
	work, err := odm_model.GetTaskTypeByCode(ctx, odm_model.ProjectTaskTypeWork)
	require.NoError(t, err)
	task := &odm_model.ProjectTask{
		TaskTitle: "手工任务", TaskTypeID: work.ID, RequirementID: requirement.ID,
		InitiatorID: env.Doer.ID, AssigneeID: env.Doer.ID,
	}
	require.NoError(t, CreateProjectTask(ctx, env.Doer, task))
	values := decodeRequirementExt(task.ExtJSON)
	assert.Equal(t, "first", values["inquiry_type"])
	assert.Equal(t, int64(0), extNumber(t, task.ExtJSON, "default_qty"))
	assert.Equal(t, false, values["default_flag"])
}

func TestSchemaFillHistoryKeepsOriginalValues(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	publishTaskTestSchema(t, env.taskTestEnv, schemaFillFixedJSON)
	requirement, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
		Title: "历史版本", RequirementTypeID: env.Category.ID,
		LeadID: insertTestOwnerLead(t, env.Customer.ID, env.Doer.ID),
	})
	require.NoError(t, err)
	work, err := odm_model.GetTaskTypeByCode(ctx, odm_model.ProjectTaskTypeWork)
	require.NoError(t, err)
	task := &odm_model.ProjectTask{
		TaskTitle: "历史任务", TaskTypeID: work.ID, RequirementID: requirement.ID,
		InitiatorID: env.Doer.ID, AssigneeID: env.Doer.ID,
	}
	require.NoError(t, CreateProjectTask(ctx, env.Doer, task))
	original := task.ExtJSON
	originalVersion := task.SchemaVersion
	publishTaskTestSchema(t, env.taskTestEnv, `{
	  "type":"object","additionalProperties":false,"properties":{
	    "inquiry_type":{"title":"询价类型","x-control":"select","type":"string","enum":["first","again"],"x-auto-fill":true,"x-fill-source":{"type":"fixed","value":"again"}}
	  }
	}`)
	reloaded, err := GetProjectTaskByID(ctx, task.ID)
	require.NoError(t, err)
	assert.Equal(t, originalVersion, reloaded.SchemaVersion)
	assert.Equal(t, original, reloaded.ExtJSON)
	assert.Equal(t, "first", decodeRequirementExt(reloaded.ExtJSON)["inquiry_type"])
}

func TestSaveSchemaDraftRejectsUnknownFillPath(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	work, err := odm_model.GetTaskTypeByCode(ctx, odm_model.ProjectTaskTypeWork)
	require.NoError(t, err)
	draft, err := CreateSchemaDraft(ctx, env.Doer, odm_model.SchemaObjectTask, work.ID, 0)
	require.NoError(t, err)
	err = SaveSchemaDraft(ctx, env.Doer, odm_model.SchemaObjectTask, work.ID, draft.Version, `{
	  "type":"object","additionalProperties":false,"properties":{
	    "a_b":{"title":"x","x-control":"number","type":"integer","x-auto-fill":true,"x-fill-source":{"type":"relation","path":"requirement.bom.supplier.id"}}
	  }
	}`, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "不在可用来源中")
}
