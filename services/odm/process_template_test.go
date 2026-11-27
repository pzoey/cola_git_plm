// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The T07 tests use the 「物料询价」 example: a requirement field 包材规格,
// item 1 「确认包材规格」 completes only with 包材规格 filled, item 2
// 「联系供应商询价」 starts only when 包材规格 has a value. All data is test
// data, not seeded business configuration.

const processTestRequirementSchema = `{
  "type": "object",
  "additionalProperties": false,
  "properties": {
    "packaging_spec": {"title": "包材规格", "x-control": "text", "type": "string", "maxLength": 200}
  }
}`

const processTestTemplateV1 = `{
  "name": "物料询价",
  "items": [
    {
      "key": "confirm_spec", "title": "确认包材规格", "task_type": "work",
      "suggested_role": "采购", "due_offset_days": 2,
      "complete_task_fields": ["result_text"],
      "complete_requirement_fields": ["packaging_spec"]
    },
    {
      "key": "supplier_quote", "title": "联系供应商询价", "task_type": "work",
      "start_offset_days": 2, "due_offset_days": 5,
      "start_conditions": [{"field": "packaging_spec", "operator": "is_not_empty"}]
    }
  ]
}`

type processTestEnv struct {
	*taskTestEnv
	Category *odm_model.RequirementType
	Customer *odm_model.Customer
	Template *odm_model.RequirementProcessTemplate
}

func setupProcessTestEnv(t *testing.T) *processTestEnv {
	t.Helper()
	env := &processTestEnv{taskTestEnv: setupTaskTestEnv(t)}
	ctx := t.Context()
	require.NoError(t, SaveRequirementTypeWithCode(ctx, 0, "t07_material_inquiry", "T07物料询价", "", "enabled", 0))
	category, err := odm_model.GetRequirementTypeByCode(ctx, "t07_material_inquiry")
	require.NoError(t, err)
	env.Category = category
	publishRequirementTestSchema(t, env.taskTestEnv, category.ID, processTestRequirementSchema)
	env.Customer = &odm_model.Customer{CustomerCode: "T07-C", CustomerName: "T07客户", Status: "enabled"}
	require.NoError(t, odm_model.CreateCustomer(ctx, env.Customer))
	env.Template = publishProcessTestTemplate(t, env, processTestTemplateV1)
	return env
}

func publishProcessTestTemplate(t *testing.T, env *processTestEnv, raw string) *odm_model.RequirementProcessTemplate {
	t.Helper()
	ctx := t.Context()
	draft, err := CreateProcessTemplateDraft(ctx, env.Doer, env.Category.ID, 0)
	require.NoError(t, err)
	require.NoError(t, SaveProcessTemplateDraft(ctx, env.Doer, env.Category.ID, draft.Version, raw, ""))
	require.NoError(t, PublishProcessTemplate(ctx, env.Doer, env.Category.ID, draft.Version))
	tpl, err := odm_model.GetRequirementProcessTemplate(ctx, env.Category.ID, draft.Version)
	require.NoError(t, err)
	require.NotNil(t, tpl)
	return tpl
}

// createProcessRequirement registers a requirement with every template item
// of the active version confirmed, as the new requirement form posts it.
func createProcessRequirement(t *testing.T, env *processTestEnv, title string) (*odm_model.ProjectRequirement, []*RequirementTaskItem) {
	t.Helper()
	ctx := t.Context()
	tpl, err := odm_model.GetActiveRequirementProcessTemplate(ctx, env.Category.ID)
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
	requirement, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID, LeadID: insertTestOwnerLead(t, env.Customer.ID, env.Doer.ID), Title: title,
		RequirementTypeID: env.Category.ID, ExtForm: url.Values{}, Process: sel,
	})
	require.NoError(t, err)
	tasks, err := ListRequirementTasks(ctx, env.Doer, requirement)
	require.NoError(t, err)
	return requirement, tasks
}

func itoa64(v int64) string { return strconv.FormatInt(v, 10) }

func setPackagingSpec(t *testing.T, env *processTestEnv, requirement *odm_model.ProjectRequirement, value string) {
	t.Helper()
	require.NoError(t, UpdateRequirement(t.Context(), env.Doer, requirement.ID, RequirementInput{
		OwnerID: requirement.OwnerID, Title: requirement.Title,
		ExtForm: url.Values{RequirementExtPrefix(env.Category.ID) + "packaging_spec": {value}},
	}))
}

func countBusinessEvents(t *testing.T, eventType string, taskID, requirementID int64) int64 {
	t.Helper()
	cond := db.GetEngine(t.Context()).Where("event_type = ?", eventType)
	if taskID > 0 {
		cond = cond.And("task_id = ?", taskID)
	}
	if requirementID > 0 {
		cond = cond.And("requirement_id = ?", requirementID)
	}
	count, err := cond.Count(new(odm_model.BusinessEvent))
	require.NoError(t, err)
	return count
}

func TestProcessTemplateValidation(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()

	assert.Equal(t, 1, env.Template.Version)
	assert.True(t, env.Template.IsPublished())
	cfg, err := ParseProcessTemplateConfig(env.Template.ConfigJSON)
	require.NoError(t, err)
	require.Len(t, cfg.Items, 2)
	cond := cfg.Items[1].StartConditions[0]
	assert.Equal(t, "包材规格", cond.Label, "labels are snapshot on save")
	assert.Equal(t, FieldSourceExtension, cond.Source)
	assert.Equal(t, SchemaControlText, cond.FieldType)
	assert.Equal(t, "执行结果", cfg.Items[0].CompleteTaskFields[0].Label)
	assert.Equal(t, ProcessAssigneeRequirementOwner, cfg.Items[0].Assignee)

	// A published version cannot be overwritten.
	err = SaveProcessTemplateDraft(ctx, env.Doer, env.Category.ID, env.Template.Version, processTestTemplateV1, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "不可覆盖")

	cases := map[string]string{
		"unknown field":         `{"items":[{"key":"a1","title":"x","task_type":"work","start_conditions":[{"field":"no_such","operator":"is_empty"}]}]}`,
		"operator not for text": `{"items":[{"key":"a1","title":"x","task_type":"work","start_conditions":[{"field":"packaging_spec","operator":"gt","value":"1"}]}]}`,
		"eq without value":      `{"items":[{"key":"a1","title":"x","task_type":"work","start_conditions":[{"field":"packaging_spec","operator":"eq"}]}]}`,
		"common not editable":   `{"items":[{"key":"a1","title":"x","task_type":"work","complete_requirement_fields":["title"]}]}`,
		"unknown task field":    `{"items":[{"key":"a1","title":"x","task_type":"work","complete_task_fields":["packaging_spec"]}]}`,
		"unknown task type":     `{"items":[{"key":"a1","title":"x","task_type":"no_such_type"}]}`,
		"duplicate key":         `{"items":[{"key":"a1","title":"x","task_type":"work"},{"key":"a1","title":"y","task_type":"work"}]}`,
		"due before start":      `{"items":[{"key":"a1","title":"x","task_type":"work","start_offset_days":3,"due_offset_days":1}]}`,
		"unknown property":      `{"items":[{"key":"a1","title":"x","task_type":"work","script":"x"}]}`,
	}
	for name, raw := range cases {
		_, _, err := NormalizeProcessTemplateConfig(ctx, env.Category.ID, raw)
		assert.Error(t, err, name)
	}

	// Empty and filled semantics of the operators (SDD §26.3).
	for _, tc := range []struct {
		fieldType, operator string
		current, expected   any
		want                bool
	}{
		{SchemaControlText, OperatorIsNotEmpty, "  ", nil, false},
		{SchemaControlText, OperatorIsNotEmpty, "300g", nil, true},
		{SchemaControlNumber, OperatorIsNotEmpty, float64(0), nil, true},
		{SchemaControlBoolean, OperatorIsNotEmpty, false, nil, true},
		{SchemaControlMultiSelect, OperatorIsEmpty, []any{}, nil, true},
		{SchemaControlNumber, OperatorGte, float64(0), float64(0), true},
		{SchemaControlText, OperatorNeq, nil, "a", true},
		{SchemaControlDate, OperatorLt, "2026-01-01", "2026-02-01", true},
		{SchemaControlMultiSelect, OperatorContains, []any{"a", "b"}, "b", true},
	} {
		got, err := compareProcessValue(tc.fieldType, tc.operator, tc.current, tc.expected)
		require.NoError(t, err)
		assert.Equal(t, tc.want, got, "%s %s %v", tc.fieldType, tc.operator, tc.current)
	}
}

func TestProcessGenerationSnapshotAndIdempotency(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()

	requirement, tasks := createProcessRequirement(t, env, "T07 生成")
	require.Len(t, tasks, 2)
	assert.Equal(t, "确认包材规格", tasks[0].TaskTitle)
	assert.Equal(t, "联系供应商询价", tasks[1].TaskTitle)
	for _, task := range tasks {
		assert.Equal(t, odm_model.ProjectTaskStatusPlanned, task.TaskStatus)
		assert.Equal(t, env.Template.ID, task.ProcessTemplateID)
		assert.Equal(t, 1, task.ProcessTemplateVersion)
		assert.NotZero(t, task.ProcessInstanceID)
		assert.NotZero(t, task.ProcessItemID)
		assert.Equal(t, env.Doer.ID, task.AssigneeID, "default assignee is the requirement owner")
		assert.False(t, task.DueAt.IsZero())
	}
	assert.Equal(t, "confirm_spec", tasks[0].ProcessItemKey)
	snapshot, err := ParseProcessTaskConfig(tasks[1].ProcessConfigJSON)
	require.NoError(t, err)
	require.Len(t, snapshot.StartConditions, 1)
	assert.Equal(t, requirement.SchemaVersion, snapshot.RequirementSchemaVersion)

	instance, err := odm_model.GetRequirementProcessInstance(ctx, requirement.ID, 1)
	require.NoError(t, err)
	require.NotNil(t, instance)
	assert.Equal(t, 1, instance.TemplateVersion)
	assert.Contains(t, instance.ItemsJSON, "supplier_quote")

	// Generating the same round again creates nothing.
	sel := &RequirementProcessSelection{TemplateID: env.Template.ID, Items: []*RequirementProcessItemInput{{Key: "confirm_spec", Include: true}}}
	require.NoError(t, db.WithTx(ctx, func(ctx context.Context) error {
		return generateRequirementProcess(ctx, env.Doer, requirement, sel)
	}))
	again, err := ListRequirementTasks(ctx, env.Doer, requirement)
	require.NoError(t, err)
	assert.Len(t, again, 2)
	_, err = db.GetEngine(ctx).Insert(&odm_model.RequirementProcessItem{
		InstanceID: instance.ID, RequirementID: requirement.ID, TemplateVersion: 1, ItemKey: "confirm_spec", Round: 1,
	})
	require.Error(t, err, "the idempotency key is unique")

	// The creator may drop items and add a manual one.
	form := url.Values{ProcessFormTemplate: {itoa64(env.Template.ID)}}
	form.Add(ProcessFormKeys, "confirm_spec")
	form.Add(ProcessFormKeys, "supplier_quote")
	form.Add(ProcessFormKeys, "manual_1")
	form.Set("process.include.confirm_spec", "1")
	work, err := odm_model.GetTaskTypeByCode(ctx, odm_model.ProjectTaskTypeWork)
	require.NoError(t, err)
	form.Set("process.title.manual_1", "寄样确认")
	form.Set("process.type.manual_1", itoa64(work.ID))
	form.Set("process.order.manual_1", "5")
	form.Set("process.assignee.manual_1", env.User2.Name)
	adjusted, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID, LeadID: insertTestOwnerLead(t, env.Customer.ID, env.Doer.ID), Title: "T07 调整",
		RequirementTypeID: env.Category.ID, ExtForm: url.Values{}, Process: ReadRequirementProcessSelection(form),
	})
	require.NoError(t, err)
	adjustedTasks, err := ListRequirementTasks(ctx, env.Doer, adjusted)
	require.NoError(t, err)
	require.Len(t, adjustedTasks, 2)
	titles := []string{adjustedTasks[0].TaskTitle, adjustedTasks[1].TaskTitle}
	assert.ElementsMatch(t, []string{"确认包材规格", "寄样确认"}, titles)
	for _, task := range adjustedTasks {
		if task.TaskTitle == "寄样确认" {
			assert.Equal(t, env.User2.ID, task.AssigneeID)
			assert.Empty(t, task.ProcessConfigJSON)
		}
	}

	// A category without a template keeps the existing flow.
	require.NoError(t, SaveRequirementTypeWithCode(ctx, 0, "t07_plain", "T07无模板", "", "enabled", 0))
	plainType, err := odm_model.GetRequirementTypeByCode(ctx, "t07_plain")
	require.NoError(t, err)
	plain, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID, LeadID: insertTestOwnerLead(t, env.Customer.ID, env.Doer.ID), Title: "T07 无模板", RequirementTypeID: plainType.ID,
	})
	require.NoError(t, err)
	plainTasks, err := ListRequirementTasks(ctx, env.Doer, plain)
	require.NoError(t, err)
	assert.Empty(t, plainTasks)
}

func TestProcessStartConditionBlocksRelease(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	requirement, tasks := createProcessRequirement(t, env, "T07 下达校验")
	quote := tasks[1]
	require.NotNil(t, quote.StartCheck)
	assert.False(t, quote.StartCheck.Ready)
	assert.Contains(t, quote.StartCheck.UnmetText(), "包材规格 有值")

	err := ReleaseProjectTask(ctx, env.Doer, quote.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "启动条件未满足")
	assert.Contains(t, err.Error(), "包材规格")
	saved, err := GetProjectTaskByID(ctx, quote.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.ProjectTaskStatusPlanned, saved.TaskStatus)

	// Blank text is still empty.
	setPackagingSpec(t, env, requirement, "   ")
	require.Error(t, ReleaseProjectTask(ctx, env.Doer, quote.ID))

	setPackagingSpec(t, env, requirement, "300g 白卡 双面覆膜")
	requirement, err = odm_model.GetProjectRequirementByID(ctx, requirement.ID)
	require.NoError(t, err)
	refreshed, err := ListRequirementTasks(ctx, env.Doer, requirement)
	require.NoError(t, err)
	require.NotNil(t, refreshed[1].StartCheck)
	assert.True(t, refreshed[1].StartCheck.Ready)
	require.NoError(t, ReleaseProjectTask(ctx, env.Doer, quote.ID))

	// Released tasks are not re-evaluated when the field is cleared.
	setPackagingSpec(t, env, requirement, "")
	released, err := GetProjectTaskByID(ctx, quote.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.ProjectTaskStatusPending, released.TaskStatus)
	requirement, err = odm_model.GetProjectRequirementByID(ctx, requirement.ID)
	require.NoError(t, err)
	refreshed, err = ListRequirementTasks(ctx, env.Doer, requirement)
	require.NoError(t, err)
	assert.Nil(t, refreshed[1].StartCheck)
}

func TestProcessCompletionBackfillsRequirement(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	requirement, tasks := createProcessRequirement(t, env, "T07 完成回填")
	confirm := tasks[0]
	require.NoError(t, ReleaseProjectTask(ctx, env.Doer, confirm.ID))

	requirement, err := odm_model.GetProjectRequirementByID(ctx, requirement.ID)
	require.NoError(t, err)
	version := completionRequirementVersion(requirement)
	extBefore := requirement.ExtJSON

	// Empty values are rejected and nothing is saved.
	err = CompleteProjectTaskWithFields(ctx, env.Doer, confirm.ID, url.Values{
		ProcessCompleteVersionName:                  {version},
		ProcessCompleteTaskPrefix + "result_text":   {"已与客户确认"},
		ProcessCompleteReqPrefix + "packaging_spec": {"  "},
	})
	var failure *TaskCompletionError
	require.ErrorAs(t, err, &failure)
	assert.Contains(t, failure.Requirement, "packaging_spec")
	assert.Contains(t, err.Error(), "包材规格")
	saved, err := GetProjectTaskByID(ctx, confirm.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.ProjectTaskStatusPending, saved.TaskStatus)
	assert.Empty(t, saved.ResultText)
	unchanged, err := odm_model.GetProjectRequirementByID(ctx, requirement.ID)
	require.NoError(t, err)
	assert.Equal(t, extBefore, unchanged.ExtJSON)

	// Fields outside the configuration are refused.
	err = CompleteProjectTaskWithFields(ctx, env.Doer, confirm.ID, url.Values{
		ProcessCompleteVersionName:                  {version},
		ProcessCompleteTaskPrefix + "result_text":   {"已与客户确认"},
		ProcessCompleteReqPrefix + "packaging_spec": {"300g 白卡"},
		ProcessCompleteReqPrefix + "title":          {"改标题"},
	})
	require.ErrorAs(t, err, &failure)
	assert.Contains(t, failure.Unauthorized, "需求·title")

	// A stale form is a conflict.
	err = CompleteProjectTaskWithFields(ctx, env.Doer, confirm.ID, url.Values{
		ProcessCompleteVersionName:                  {"stale"},
		ProcessCompleteTaskPrefix + "result_text":   {"已与客户确认"},
		ProcessCompleteReqPrefix + "packaging_spec": {"300g 白卡"},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "已被他人修改")

	// Filled: one commit saves the result, backfills the requirement, records
	// the change and completes the task with both events.
	require.NoError(t, CompleteProjectTaskWithFields(ctx, env.Doer, confirm.ID, url.Values{
		ProcessCompleteVersionName:                  {version},
		ProcessCompleteTaskPrefix + "result_text":   {"已与客户确认"},
		ProcessCompleteReqPrefix + "packaging_spec": {"300g 白卡"},
	}))
	done, err := GetProjectTaskByID(ctx, confirm.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.ProjectTaskStatusCompleted, done.TaskStatus)
	assert.Equal(t, "已与客户确认", done.ResultText)
	filled, err := odm_model.GetProjectRequirementByID(ctx, requirement.ID)
	require.NoError(t, err)
	assert.JSONEq(t, `{"packaging_spec":"300g 白卡"}`, filled.ExtJSON)
	changes, err := ListRequirementChanges(ctx, requirement.ID, 20)
	require.NoError(t, err)
	require.NotEmpty(t, changes)
	assert.Equal(t, "修改", changes[0].Operation)
	assert.Equal(t, int64(1), countBusinessEvents(t, odm_model.BusinessEventTaskCompleted, confirm.ID, 0))
	assert.Equal(t, int64(1), countBusinessEvents(t, odm_model.BusinessEventRequirementUpdated, 0, requirement.ID))

	// Only pending or in-progress tasks complete.
	err = CompleteProjectTaskWithFields(ctx, env.Doer, confirm.ID, url.Values{
		ProcessCompleteVersionName:                  {completionRequirementVersion(filled)},
		ProcessCompleteTaskPrefix + "result_text":   {"再次完成"},
		ProcessCompleteReqPrefix + "packaging_spec": {"300g 白卡"},
	})
	require.Error(t, err)

	// The backfilled value satisfies the start condition of item 2.
	require.NoError(t, ReleaseProjectTask(ctx, env.Doer, tasks[1].ID))
}

func TestProcessTemplateNewVersionKeepsSnapshot(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	requirement, tasks := createProcessRequirement(t, env, "T07 快照")

	// v2 drops the completion fields and asks for a specific spec value.
	v2 := strings.Replace(processTestTemplateV1, `"complete_requirement_fields": ["packaging_spec"]`, `"complete_requirement_fields": []`, 1)
	v2 = strings.Replace(v2, `{"field": "packaging_spec", "operator": "is_not_empty"}`, `{"field": "packaging_spec", "operator": "eq", "value": "仅限A规格"}`, 1)
	require.NotEqual(t, processTestTemplateV1, v2)
	second := publishProcessTestTemplate(t, env, v2)
	assert.Equal(t, 2, second.Version)

	// Existing tasks keep version 1: item 2 still only needs a value.
	setPackagingSpec(t, env, requirement, "B 规格")
	require.NoError(t, ReleaseProjectTask(ctx, env.Doer, tasks[1].ID))

	// Item 1 still requires the requirement field on completion.
	require.NoError(t, ReleaseProjectTask(ctx, env.Doer, tasks[0].ID))
	saved, err := GetProjectTaskByID(ctx, tasks[0].ID)
	require.NoError(t, err)
	cfg, err := ParseProcessTaskConfig(saved.ProcessConfigJSON)
	require.NoError(t, err)
	assert.Equal(t, 1, cfg.TemplateVersion)
	require.Len(t, cfg.CompleteRequirementFields, 1)
	requirement, err = odm_model.GetProjectRequirementByID(ctx, requirement.ID)
	require.NoError(t, err)
	err = CompleteProjectTaskWithFields(ctx, env.Doer, tasks[0].ID, url.Values{
		ProcessCompleteVersionName:                {completionRequirementVersion(requirement)},
		ProcessCompleteTaskPrefix + "result_text": {"已确认"},
	})
	var failure *TaskCompletionError
	require.ErrorAs(t, err, &failure)
	assert.Contains(t, failure.Requirement, "packaging_spec")

	// New requirements use version 2.
	_, newTasks := createProcessRequirement(t, env, "T07 新版本")
	require.Len(t, newTasks, 2)
	assert.Equal(t, 2, newTasks[0].ProcessTemplateVersion)
	newCfg, err := ParseProcessTaskConfig(newTasks[0].ProcessConfigJSON)
	require.NoError(t, err)
	assert.Empty(t, newCfg.CompleteRequirementFields)
}

// TestProcessGenerationWithRequirementApproval covers a requirement that
// enters an approval flow: the approval instance is created before the
// action items, so the initiator can read the pending requirement when its
// planned tasks are generated in the same transaction.
func TestProcessGenerationWithRequirementApproval(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	_, err := db.GetEngine(ctx).Insert(&odm_model.ApprovalDefinition{
		Code: "t07_requirement_flow", BusinessObjectCode: "requirement", Name: "T07 需求审批",
		DefinitionJSON: `{"steps":[{"name":"审批","approver":{"type":"user","user_ids":[2]}}]}`,
		Version:        1, Enabled: true, CreatedBy: env.Doer.ID,
	})
	require.NoError(t, err)

	requirement, tasks := createProcessRequirement(t, env, "T07 审批中生成")
	assert.False(t, requirement.IsApproved, "the requirement waits for approval")
	pending, err := odm_model.GetPendingApprovalInstanceByBusiness(ctx, "requirement", requirement.ID)
	require.NoError(t, err)
	require.NotNil(t, pending)
	require.Len(t, tasks, 2)
	// The requirement approval takes precedence over the start conditions:
	// no release button, and the server rejects with the approval message
	// even for an item whose start conditions are unmet.
	for _, task := range tasks {
		assert.Equal(t, odm_model.ProjectTaskStatusPlanned, task.TaskStatus)
		assert.True(t, task.RequirementNotApproved)
		err = ReleaseProjectTask(ctx, env.Doer, task.ID)
		require.Error(t, err, "tasks of a pending requirement are released only after approval")
		assert.Contains(t, err.Error(), RequirementNotApprovedForRelease)
	}
}

// TestProcessCompletionPermission checks that completing needs the doer's own
// permission (assignee or administrator) and read access to the requirement;
// the template only limits the fields.
func TestProcessCompletionPermission(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()
	requirement, tasks := createProcessRequirement(t, env, "T07 完成权限")
	confirm := tasks[0]
	require.NoError(t, ReleaseProjectTask(ctx, env.Doer, confirm.ID))
	env.User2.IsAdmin = false

	requirement, err := odm_model.GetProjectRequirementByID(ctx, requirement.ID)
	require.NoError(t, err)
	form := url.Values{
		ProcessCompleteVersionName:                  {completionRequirementVersion(requirement)},
		ProcessCompleteTaskPrefix + "result_text":   {"已确认"},
		ProcessCompleteReqPrefix + "packaging_spec": {"300g 白卡"},
	}

	// Not the assignee.
	task, err := GetProjectTaskByID(ctx, confirm.ID)
	require.NoError(t, err)
	assert.False(t, CanCompleteProjectTask(ctx, env.User2, task, requirement))
	err = CompleteProjectTaskWithFields(ctx, env.User2, confirm.ID, form)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "只有任务处理人或管理员")

	// The assignee without read access to the requirement.
	_, err = db.GetEngine(ctx).ID(confirm.ID).Cols("assignee_id").Update(&odm_model.ProjectTask{AssigneeID: env.User2.ID})
	require.NoError(t, err)
	_, err = db.GetEngine(ctx).Where("object_code = ?", "requirement").Delete(new(odm_model.DataRightConfig))
	require.NoError(t, err)
	_, err = db.GetEngine(ctx).Insert(&odm_model.DataRightConfig{ObjectCode: "requirement", Visibility: odm_model.DataVisibilityManagement, Enabled: true})
	require.NoError(t, err)
	task, err = GetProjectTaskByID(ctx, confirm.ID)
	require.NoError(t, err)
	assert.False(t, CanCompleteProjectTask(ctx, env.User2, task, requirement))
	err = CompleteProjectTaskWithFields(ctx, env.User2, confirm.ID, form)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "无权读取任务所属需求")
	unchanged, err := odm_model.GetProjectRequirementByID(ctx, requirement.ID)
	require.NoError(t, err)
	assert.Equal(t, requirement.ExtJSON, unchanged.ExtJSON)
	saved, err := GetProjectTaskByID(ctx, confirm.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.ProjectTaskStatusPending, saved.TaskStatus)

	// With read access the assignee completes.
	_, err = db.GetEngine(ctx).Where("object_code = ?", "requirement").Delete(new(odm_model.DataRightConfig))
	require.NoError(t, err)
	assert.True(t, CanCompleteProjectTask(ctx, env.User2, task, requirement))
	require.NoError(t, CompleteProjectTaskWithFields(ctx, env.User2, confirm.ID, form))
	done, err := GetProjectTaskByID(ctx, confirm.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.ProjectTaskStatusCompleted, done.TaskStatus)
}

// TestProcessManualRows covers the 「+」/「-」 card: no manual rows by default,
// non-contiguous manual keys after a middle row is removed, the posted rows
// shown again after a failed save, and the manual item limit.
func TestProcessManualRows(t *testing.T) {
	env := setupProcessTestEnv(t)
	ctx := t.Context()

	sections, err := BuildRequirementProcessForm(ctx, []*odm_model.RequirementType{env.Category}, nil)
	require.NoError(t, err)
	require.Len(t, sections, 1)
	for _, row := range sections[0].Rows {
		assert.False(t, row.Manual, "manual rows are added with 「+」, not shown by default")
	}
	assert.Len(t, sections[0].Rows, 2)
	assert.Equal(t, 1, sections[0].NextManualIndex)
	assert.Equal(t, ProcessManualLimit, sections[0].ManualLimit)

	work, err := odm_model.GetTaskTypeByCode(ctx, odm_model.ProjectTaskTypeWork)
	require.NoError(t, err)
	form := url.Values{ProcessFormTemplate: {itoa64(env.Template.ID)}}
	form.Add(ProcessFormKeys, "confirm_spec")
	form.Add(ProcessFormKeys, "supplier_quote")
	form.Set("process.include.confirm_spec", "1")
	form.Set("process.include.supplier_quote", "1")
	// manual_2 was removed on the page; manual_x is not a manual key.
	for _, key := range []string{"manual_1", "manual_3", "manual_x"} {
		form.Add(ProcessFormKeys, key)
		form.Set("process.title."+key, "手工 "+key)
		form.Set("process.type."+key, itoa64(work.ID))
	}
	sel := ReadRequirementProcessSelection(form)
	require.NotNil(t, sel)
	assert.NotNil(t, sel.Item("manual_3"))
	assert.Nil(t, sel.Item("manual_x"))

	sections, err = BuildRequirementProcessForm(ctx, []*odm_model.RequirementType{env.Category}, sel)
	require.NoError(t, err)
	manual := make([]string, 0)
	for _, row := range sections[0].Rows {
		if row.Manual {
			manual = append(manual, row.Key)
		}
	}
	assert.Equal(t, []string{"manual_1", "manual_3"}, manual, "the added rows are shown again after a failed save")
	assert.Equal(t, 2, sections[0].ManualCount)
	assert.Equal(t, 4, sections[0].NextManualIndex)

	requirement, err := CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID, LeadID: insertTestOwnerLead(t, env.Customer.ID, env.Doer.ID), Title: "T07 非连续手工项",
		RequirementTypeID: env.Category.ID, ExtForm: url.Values{}, Process: sel,
	})
	require.NoError(t, err)
	tasks, err := ListRequirementTasks(ctx, env.Doer, requirement)
	require.NoError(t, err)
	assert.Len(t, tasks, 4)

	for _, key := range []string{"manual_4", "manual_9"} {
		form.Add(ProcessFormKeys, key)
		form.Set("process.title."+key, "手工 "+key)
		form.Set("process.type."+key, itoa64(work.ID))
	}
	_, err = CreateRequirement(ctx, RequirementInput{
		CustomerID: env.Customer.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID, LeadID: insertTestOwnerLead(t, env.Customer.ID, env.Doer.ID), Title: "T07 手工项超限",
		RequirementTypeID: env.Category.ID, ExtForm: url.Values{}, Process: ReadRequirementProcessSelection(form),
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "手工行动项最多")
}
