// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// Completion with required fields (PRD §26.5, SDD §26.5).
//
// A generated task whose snapshot names completion fields is completed with
// one form: the task result fields and, under 「需补充的需求资料」, the
// requirement fields the task may edit. One transaction locks and re-reads
// the task and the requirement, merges only the configured fields, validates
// the final values (all configured fields are required; empty text and empty
// selections are empty, 0 and false are filled), saves the requirement with
// its T03 change record and the T05 requirement.updated event, and completes
// the task with its change record and the task.completed event. Any missing
// value, invalid value, field outside the configuration or concurrent change
// rolls everything back and names the fields.

// Form names of the completion form.
const (
	ProcessCompleteTaskPrefix  = "complete.task."
	ProcessCompleteReqPrefix   = "complete.req."
	ProcessCompleteVersionName = "complete.requirement_version"
)

// TaskCompletionError lists the field problems of a completion attempt.
type TaskCompletionError struct {
	Task         FieldErrors
	Requirement  FieldErrors
	Unauthorized []string
	labels       map[string]string
}

func (e *TaskCompletionError) empty() bool {
	return len(e.Task) == 0 && len(e.Requirement) == 0 && len(e.Unauthorized) == 0
}

func (e *TaskCompletionError) Error() string {
	parts := make([]string, 0)
	add := func(prefix string, errs FieldErrors) {
		keys := make([]string, 0, len(errs))
		for key := range errs {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			label := e.labels[prefix+key]
			if label == "" {
				label = key
			}
			parts = append(parts, label+"："+errs[key])
		}
	}
	add("task.", e.Task)
	add("req.", e.Requirement)
	if len(e.Unauthorized) > 0 {
		parts = append(parts, "不在本任务可编辑范围内的字段："+strings.Join(e.Unauthorized, "、"))
	}
	return "完成条件未满足，已全部回滚：" + strings.Join(parts, "；")
}

// TaskCompletionForm is the view model of the completion form.
type TaskCompletionForm struct {
	TaskFields         []*SchemaFormField
	RequirementFields  []*SchemaFormField
	RequirementVersion string
}

// EnsureCanCompleteProjectTask checks who may complete a task: its assignee
// or a site administrator, who must also be able to read the requirement the
// task belongs to. The task template only limits which requirement fields a
// completion may write; it never grants the right to complete. requirement
// may be nil; it is then loaded from the task.
func EnsureCanCompleteProjectTask(ctx context.Context, doer *user_model.User, task *odm_model.ProjectTask, requirement *odm_model.ProjectRequirement) error {
	if doer == nil || doer.ID <= 0 {
		return fmt.Errorf("当前用户无效")
	}
	if task == nil {
		return fmt.Errorf("ODM任务不存在")
	}
	if !doer.IsAdmin && doer.ID != task.AssigneeID {
		return fmt.Errorf("只有任务处理人或管理员可以完成任务")
	}
	if task.RequirementID <= 0 {
		return nil
	}
	if requirement == nil || requirement.ID != task.RequirementID {
		loaded, err := odm_model.GetProjectRequirementByID(ctx, task.RequirementID)
		if err != nil {
			return fmt.Errorf("任务所属工作事项不存在")
		}
		requirement = loaded
	}
	if err := EnsureCanReadRequirement(ctx, doer, requirement); err != nil {
		return fmt.Errorf("无权读取任务所属需求，不能完成任务")
	}
	return nil
}

// CanCompleteProjectTask reports EnsureCanCompleteProjectTask as a boolean
// for pages.
func CanCompleteProjectTask(ctx context.Context, doer *user_model.User, task *odm_model.ProjectTask, requirement *odm_model.ProjectRequirement) bool {
	return EnsureCanCompleteProjectTask(ctx, doer, task, requirement) == nil
}

// HasProcessCompletion reports whether a task completes with required fields.
func HasProcessCompletion(cfg *ProcessTaskConfig) bool {
	return cfg != nil && (len(cfg.CompleteTaskFields) > 0 || len(cfg.CompleteRequirementFields) > 0)
}

// processCompletionDoc builds a document of the configured fields, all
// required. Extension fields come from the saved schema version of the
// object; common fields are described here.
func processCompletionDoc(refs []*ProcessFieldRef, extDoc *SchemaDocument, objectType string) (*SchemaDocument, error) {
	doc := &SchemaDocument{byKey: map[string]*SchemaField{}}
	common := map[string]*FieldCatalogEntry{}
	for _, entry := range commonFieldsFor(objectType) {
		common[entry.Key] = entry
	}
	for _, ref := range refs {
		var field SchemaField
		switch ref.Source {
		case FieldSourceExtension:
			var source *SchemaField
			if extDoc != nil {
				source = extDoc.Field(ref.Key)
			}
			if source == nil {
				return nil, fmt.Errorf("完成字段「%s」配置有误，请联系管理员", ref.Label)
			}
			if source.Control != ref.FieldType {
				return nil, fmt.Errorf("完成字段「%s」的类型已变化，请联系管理员", ref.Label)
			}
			field = *source
		case FieldSourceCommon:
			entry := common[ref.Key]
			if entry == nil {
				return nil, fmt.Errorf("完成字段「%s」不可用，请联系管理员", ref.Label)
			}
			field = SchemaField{Key: entry.Key, Label: entry.Label, Control: entry.Type, Options: entry.Options}
		default:
			return nil, fmt.Errorf("完成字段「%s」来源未知", ref.Label)
		}
		field.Required = true
		doc.Fields = append(doc.Fields, &field)
		doc.byKey[field.Key] = &field
	}
	return doc, nil
}

// completionRequirementVersion fingerprints the requirement as shown in the
// form, so a concurrent edit is detected on submit.
func completionRequirementVersion(requirement *odm_model.ProjectRequirement) string {
	if requirement == nil {
		return ""
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{
		fmt.Sprint(requirement.UpdatedAt.Unix()), requirement.ExtJSON, requirement.ExpectedResult,
		requirement.AcceptanceCriteria, requirement.Priority, requirement.ExpectedCompletionDate(),
	}, "\x00")))
	return hex.EncodeToString(sum[:8])
}

func taskCommonValue(task *odm_model.ProjectTask, key string) any {
	if key == "result_text" {
		return strings.TrimSpace(task.ResultText)
	}
	return nil
}

func currentCompletionValues(doc *SchemaDocument, ext map[string]any, common func(string) any) map[string]any {
	values := map[string]any{}
	for _, field := range doc.Fields {
		if value, ok := ext[field.Key]; ok {
			values[field.Key] = value
		} else if value := common(field.Key); value != nil {
			values[field.Key] = value
		}
	}
	return values
}

func completionDocs(ctx context.Context, task *odm_model.ProjectTask, requirement *odm_model.ProjectRequirement, cfg *ProcessTaskConfig) (taskDoc, taskExtDoc, reqDoc, reqExtDoc *SchemaDocument, err error) {
	if task.SchemaVersion > 0 {
		if taskExtDoc, err = TaskSchemaDocument(ctx, task); err != nil {
			return nil, nil, nil, nil, fieldConfigError(fmt.Errorf("读取任务分类 Schema 失败：%w", err))
		}
	}
	if taskDoc, err = processCompletionDoc(cfg.CompleteTaskFields, taskExtDoc, odm_model.SchemaObjectTask); err != nil {
		return nil, nil, nil, nil, err
	}
	if len(cfg.CompleteRequirementFields) > 0 {
		if requirement == nil {
			return nil, nil, nil, nil, fmt.Errorf("任务所属工作事项不存在")
		}
		if requirement.SchemaVersion > 0 {
			if reqExtDoc, err = RequirementSchemaDocument(ctx, requirement); err != nil {
				return nil, nil, nil, nil, fieldConfigError(fmt.Errorf("读取工作事项分类 Schema 失败：%w", err))
			}
		}
	}
	if reqDoc, err = processCompletionDoc(cfg.CompleteRequirementFields, reqExtDoc, odm_model.SchemaObjectRequirement); err != nil {
		return nil, nil, nil, nil, err
	}
	return taskDoc, taskExtDoc, reqDoc, reqExtDoc, nil
}

// BuildTaskCompletionForm returns the completion form of a task with
// completion fields, or nil. posted keeps the submitted values after a
// failed attempt.
func BuildTaskCompletionForm(ctx context.Context, task *odm_model.ProjectTask, requirement *odm_model.ProjectRequirement, posted url.Values, failure *TaskCompletionError) (*TaskCompletionForm, error) {
	cfg, err := ParseProcessTaskConfig(task.ProcessConfigJSON)
	if err != nil || !HasProcessCompletion(cfg) {
		return nil, err
	}
	taskDoc, _, reqDoc, _, err := completionDocs(ctx, task, requirement, cfg)
	if err != nil {
		return nil, err
	}
	var taskValues, reqValues map[string]any
	if posted != nil {
		taskValues, reqValues = taskDoc.ReadForm(posted, ProcessCompleteTaskPrefix), reqDoc.ReadForm(posted, ProcessCompleteReqPrefix)
	} else {
		taskValues = currentCompletionValues(taskDoc, decodeRequirementExt(task.ExtJSON), func(key string) any { return taskCommonValue(task, key) })
		if requirement != nil {
			reqValues = currentCompletionValues(reqDoc, decodeRequirementExt(requirement.ExtJSON), func(key string) any { return requirementCommonValue(requirement, key) })
		}
	}
	var taskErrs, reqErrs FieldErrors
	if failure != nil {
		taskErrs, reqErrs = failure.Task, failure.Requirement
	}
	form := &TaskCompletionForm{
		TaskFields:         taskDoc.FormFields(ProcessCompleteTaskPrefix, taskValues, taskErrs),
		RequirementFields:  reqDoc.FormFields(ProcessCompleteReqPrefix, reqValues, reqErrs),
		RequirementVersion: completionRequirementVersion(requirement),
	}
	if posted != nil && posted.Get(ProcessCompleteVersionName) != "" {
		form.RequirementVersion = posted.Get(ProcessCompleteVersionName)
	}
	for _, field := range form.TaskFields {
		field.ID = "odm-complete-task-" + strings.ReplaceAll(field.Key, "_", "-")
	}
	for _, field := range form.RequirementFields {
		field.ID = "odm-complete-req-" + strings.ReplaceAll(field.Key, "_", "-")
	}
	return form, nil
}

// CompleteProjectTaskWithFields completes a task. Tasks without completion
// fields use the existing rules (CompleteProjectTaskBy).
func CompleteProjectTaskWithFields(ctx context.Context, doer *user_model.User, taskID int64, form url.Values) error {
	if doer == nil || doer.ID <= 0 {
		return fmt.Errorf("当前用户无效")
	}
	task, err := GetProjectTaskByID(ctx, taskID)
	if err != nil {
		return err
	}
	cfg, err := ParseProcessTaskConfig(task.ProcessConfigJSON)
	if err != nil {
		return err
	}
	if TaskExecutionAction(cfg) != "" {
		return fmt.Errorf("该任务需先办理对应业务操作")
	}
	if !HasProcessCompletion(cfg) {
		return CompleteProjectTaskBy(ctx, doer, taskID)
	}
	err = db.WithTx(ctx, func(ctx context.Context) error {
		return completeProcessTask(ctx, doer, taskID, cfg, form)
	})
	if err != nil {
		return err
	}
	KickBusinessEventDispatch()
	return nil
}

func completeProcessTask(ctx context.Context, doer *user_model.User, taskID int64, cfg *ProcessTaskConfig, form url.Values) error {
	// 1. Lock and re-read the task.
	task := new(odm_model.ProjectTask)
	has, err := db.GetEngine(ctx).ID(taskID).ForUpdate().Get(task)
	if err != nil {
		return fmt.Errorf("读取ODM任务失败: %w", err)
	}
	if !has {
		return fmt.Errorf("ODM任务不存在")
	}
	if task.TaskStatus == odm_model.ProjectTaskStatusPlanned {
		return fmt.Errorf("计划中的任务需先正式下达，才能完成")
	}
	if task.TaskStatus != odm_model.ProjectTaskStatusPending && task.TaskStatus != odm_model.ProjectTaskStatusInProgress {
		return fmt.Errorf("任务当前状态为「%s」，不能完成", projectTaskStatusLabel(task.TaskStatus))
	}
	if err := EnsureCanCompleteProjectTask(ctx, doer, task, nil); err != nil {
		return err
	}
	if err := EnsureBusinessWritable(ctx, "project_task", task.ID); err != nil {
		return err
	}
	summary, err := GetProjectTaskIssueSummary(ctx, task.ID)
	if err != nil {
		return err
	}
	if summary.Open > 0 {
		return fmt.Errorf("仍有 %d 个未关闭的工程工单，不能完成任务", summary.Open)
	}
	// T09: same inquiry check as CompleteProjectTaskBy.
	if err := ensureTaskInquiryCompleted(ctx, task); err != nil {
		return err
	}

	// 2. Lock and re-read the requirement when the task backfills it.
	var requirement *odm_model.ProjectRequirement
	if len(cfg.CompleteRequirementFields) > 0 {
		if task.RequirementID <= 0 {
			return fmt.Errorf("任务未关联工作事项，不能回填需求资料")
		}
		requirement = new(odm_model.ProjectRequirement)
		has, err := db.GetEngine(ctx).ID(task.RequirementID).ForUpdate().Get(requirement)
		if err != nil {
			return fmt.Errorf("读取工作事项失败：%w", err)
		}
		if !has {
			return fmt.Errorf("任务所属工作事项不存在")
		}
		if requirement.Status == odm_model.RequirementStatusClosed {
			return fmt.Errorf("需求已关闭，不能回填需求资料")
		}
		if err := EnsureBusinessWritable(ctx, "requirement", requirement.ID); err != nil {
			return err
		}
		if form.Get(ProcessCompleteVersionName) != completionRequirementVersion(requirement) {
			return fmt.Errorf("需求资料已被他人修改，请刷新页面确认最新内容后重新提交")
		}
	}

	taskDoc, taskExtDoc, reqDoc, reqExtDoc, err := completionDocs(ctx, task, requirement, cfg)
	if err != nil {
		return err
	}
	failure := &TaskCompletionError{Task: FieldErrors{}, Requirement: FieldErrors{}, labels: map[string]string{}}
	for _, field := range taskDoc.Fields {
		failure.labels["task."+field.Key] = "任务·" + field.Label
	}
	for _, field := range reqDoc.Fields {
		failure.labels["req."+field.Key] = "工作事项·" + field.Label
	}

	// 3. Only configured fields may be written.
	for name := range form {
		if key, ok := strings.CutPrefix(name, ProcessCompleteTaskPrefix); ok && taskDoc.Field(key) == nil {
			failure.Unauthorized = append(failure.Unauthorized, "任务·"+key)
		}
		if key, ok := strings.CutPrefix(name, ProcessCompleteReqPrefix); ok && reqDoc.Field(key) == nil {
			failure.Unauthorized = append(failure.Unauthorized, "工作事项·"+key)
		}
	}
	sort.Strings(failure.Unauthorized)

	// 4. Normalize the posted values; every configured field is required.
	taskValues, taskErr := taskDoc.ValidateData(taskDoc.ReadForm(form, ProcessCompleteTaskPrefix))
	mergeFieldErrors(failure.Task, taskErr)
	reqValues, reqErr := reqDoc.ValidateData(reqDoc.ReadForm(form, ProcessCompleteReqPrefix))
	mergeFieldErrors(failure.Requirement, reqErr)
	if !failure.empty() {
		return failure
	}

	// 5. Merge into the latest task and validate the final extension data.
	beforeTask := *task
	taskExt := decodeRequirementExt(task.ExtJSON)
	for _, ref := range cfg.CompleteTaskFields {
		if ref.Source == FieldSourceExtension {
			taskExt[ref.Key] = taskValues[ref.Key]
		} else if ref.Key == "result_text" {
			task.ResultText = schemaDisplayString(taskValues[ref.Key])
		}
	}
	if taskExtDoc != nil {
		normalized, err := taskExtDoc.ValidateData(taskExt)
		if err != nil {
			mergeFieldErrors(failure.Task, err)
			return failure
		}
		data, err := json.Marshal(normalized)
		if err != nil {
			return err
		}
		task.ExtJSON = string(data)
	}

	// 6. Merge into the latest requirement, validate and save it with its
	// change record and event.
	if requirement != nil {
		before := *requirement
		reqExt := decodeRequirementExt(requirement.ExtJSON)
		for _, ref := range cfg.CompleteRequirementFields {
			value := reqValues[ref.Key]
			if ref.Source == FieldSourceExtension {
				reqExt[ref.Key] = value
				continue
			}
			switch ref.Key {
			case "expected_result":
				requirement.ExpectedResult = schemaDisplayString(value)
			case "acceptance_criteria":
				requirement.AcceptanceCriteria = schemaDisplayString(value)
			case "priority":
				requirement.Priority = schemaDisplayString(value)
			case "expected_completion_at":
				parsed, err := ParseDate(schemaDisplayString(value))
				if err != nil {
					failure.Requirement[ref.Key] = err.Error()
					return failure
				}
				requirement.ExpectedCompletionAt = parsed
			}
		}
		if reqExtDoc != nil {
			normalized, err := reqExtDoc.ValidateData(reqExt)
			if err != nil {
				mergeFieldErrors(failure.Requirement, err)
				return failure
			}
			data, err := json.Marshal(normalized)
			if err != nil {
				return err
			}
			requirement.ExtJSON = string(data)
		}
		requirement.UpdatedBy = doer.ID
		affected, err := db.GetEngine(ctx).ID(requirement.ID).Cols(
			"expected_result", "acceptance_criteria", "priority", "expected_completion_at", "ext_json", "updated_by",
		).Update(requirement)
		if err != nil {
			return fmt.Errorf("回填需求资料失败：%w", err)
		}
		if affected == 0 {
			return fmt.Errorf("需求资料已被他人修改，请刷新后重试")
		}
		if err := recordRequirementUpdate(ctx, doer, &before, requirement); err != nil {
			return err
		}
		if err := emitRequirementUpdated(ctx, &before, requirement, doer.ID); err != nil {
			return err
		}
	}

	// 7. Complete the task.
	now := time.Now()
	task.TaskStatus, task.CompletedAt, task.UpdatedAt = odm_model.ProjectTaskStatusCompleted, now, now
	affected, err := db.GetEngine(ctx).
		Where("id = ? AND task_status = ?", task.ID, beforeTask.TaskStatus).
		Cols("task_status", "completed_at", "updated_at", "result_text", "ext_json").
		Update(task)
	if err != nil {
		return fmt.Errorf("更新ODM任务状态失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("任务状态已变化，请刷新后重试")
	}
	if err := RecordBusinessChange(ctx, BusinessChangeRequest{
		BusinessType: "project_task", BusinessID: task.ID, Operation: odm_model.BusinessChangeUpdate,
		Operator: doer, Before: &beforeTask, After: task,
	}); err != nil {
		return err
	}
	return emitTaskFinished(ctx, task, odm_model.BusinessEventTaskCompleted, doer.ID)
}

func mergeFieldErrors(target FieldErrors, err error) {
	if err == nil {
		return
	}
	if errs, ok := err.(FieldErrors); ok {
		for key, msg := range errs {
			target[key] = msg
		}
		return
	}
	target["_"] = err.Error()
}
