// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

const (
	TaskActionLeadFollowup        = "lead.followup"
	TaskActionRequirementFollowup = "requirement.followup"
)

// ProcessTaskTarget selects one record of a registered object. Object and
// source are validated as a pair; an explicit Field is an extension key of
// the owning work item's Schema and is never read from the task submit form.
type ProcessTaskTarget struct {
	Object string `json:"object"`
	Source string `json:"source,omitempty"`
	Field  string `json:"field,omitempty"`
	Action string `json:"action,omitempty"`
}

var taskExecutionSources = map[string]string{
	"requirement": "requirement", "lead": "requirement.lead",
	"project": "requirement.project", "product": "requirement.lead.product",
	"product_version": "requirement.product_version",
}

func normalizeProcessTaskTarget(input *ProcessTaskTarget) (*ProcessTaskTarget, error) {
	target := ProcessTaskTarget{Object: "requirement"}
	if input != nil {
		target = *input
	}
	target.Object, target.Source, target.Field, target.Action = strings.TrimSpace(target.Object), strings.TrimSpace(target.Source), strings.TrimSpace(target.Field), strings.TrimSpace(target.Action)
	defaultSource, supported := taskExecutionSources[target.Object]
	if _, registered := BusinessObjectDefinitionByCode(target.Object); !registered || !supported {
		return nil, fmt.Errorf("任务不支持引用 %q 对象", target.Object)
	}
	if target.Source == "" {
		target.Source = defaultSource
	}
	switch target.Source {
	case defaultSource:
		if target.Field != "" {
			return nil, fmt.Errorf("仅事项字段来源可以指定 field")
		}
	case "requirement.field":
		if !schemaKeyPattern.MatchString(target.Field) {
			return nil, fmt.Errorf("事项字段来源须填写有效的字段键 field")
		}
	default:
		return nil, fmt.Errorf("对象 %q 不支持来源 %q", target.Object, target.Source)
	}
	switch target.Action {
	case "":
	case TaskActionLeadFollowup, TaskActionRequirementFollowup:
		if target.Action != target.Object+".followup" {
			return nil, fmt.Errorf("操作 %q 不属于对象 %q", target.Action, target.Object)
		}
	default:
		return nil, fmt.Errorf("尚未接入任务办理动作 %q", target.Action)
	}
	return &target, nil
}

// TaskExecutionRef is the exact polymorphic lookup key.
type TaskExecutionRef struct {
	Object string
	ID     int64
}

type TaskExecutionView struct {
	TaskExecutionRef
	Label, Name string
	ProductID   int64
	Requirement *odm_model.ProjectRequirement
	Lead        *odm_model.Lead
}

func resolveTaskExecution(ctx context.Context, doer *user_model.User, req *odm_model.ProjectRequirement, target *ProcessTaskTarget, task *odm_model.ProjectTask) (TaskExecutionRef, error) {
	spec, err := normalizeProcessTaskTarget(target)
	if err != nil {
		return TaskExecutionRef{}, err
	}
	ref := TaskExecutionRef{Object: spec.Object}
	switch spec.Source {
	case "requirement":
		ref.ID = req.ID
	case "requirement.project":
		ref.ID = req.ProjectID
	case "requirement.product_version":
		ref.ID = req.ProductVersionID
	case "requirement.lead", "requirement.lead.product":
		ids, err := odm_model.ListLeadIDsByRequirement(ctx, req.ID)
		if err != nil {
			return ref, err
		}
		var leadID int64
		if task.SourceObject == FillObjectLead && task.SourceID > 0 {
			for _, id := range ids {
				if id == task.SourceID {
					leadID = id
					break
				}
			}
		} else if len(ids) == 1 {
			leadID = ids[0]
		}
		if leadID <= 0 {
			return ref, fmt.Errorf("工作事项没有唯一可定位的来源线索")
		}
		lead, err := getLeadForFill(ctx, doer, leadID)
		if err != nil {
			return ref, err
		}
		ref.ID = lead.ID
		if spec.Object == "product" {
			ref.ID = lead.ProductID
		}
	case "requirement.field":
		ref.ID, _ = strconv.ParseInt(schemaDisplayString(decodeRequirementExt(req.ExtJSON)[spec.Field]), 10, 64)
	}
	if ref.ID <= 0 {
		return ref, fmt.Errorf("工作事项没有填写或关联所需的办理对象")
	}
	// Both cases are already checked above, including T34's trusted reads
	// of only the initial work item and lead in the current review.
	if (ref.Object == "requirement" && ref.ID == req.ID) || (ref.Object == "lead" && spec.Source == "requirement.lead") {
		return ref, nil
	}
	view, err := ReadTaskExecution(ctx, doer, ref)
	if err != nil {
		return ref, err
	}
	if view == nil {
		return ref, fmt.Errorf("找不到或无权访问任务办理对象")
	}
	return ref, nil
}

// ReadTaskExecution applies the target object's data authorization in
// addition to the caller's independent task authorization.
func ReadTaskExecution(ctx context.Context, doer *user_model.User, ref TaskExecutionRef) (*TaskExecutionView, error) {
	def, registered := BusinessObjectDefinitionByCode(ref.Object)
	if !registered || ref.ID <= 0 || taskExecutionSources[ref.Object] == "" {
		return nil, nil
	}
	readable, err := CanReadData(ctx, doer, ref.Object, ref.ID)
	if err != nil || !readable {
		return nil, err
	}
	view := &TaskExecutionView{TaskExecutionRef: ref, Label: def.Name}
	switch ref.Object {
	case "requirement":
		req, err := odm_model.GetProjectRequirementByID(ctx, ref.ID)
		if err != nil || !CanReadExecutionRequirement(ctx, doer, req) {
			return nil, nil
		}
		view.Name, view.Requirement = req.Title, req
	case "lead":
		lead, err := GetReadableLead(ctx, doer, ref.ID)
		if err != nil {
			return nil, nil
		}
		view.Name, view.Lead = lead.Name, lead
	case "project":
		project, err := odm_model.GetProjectByID(ctx, ref.ID)
		if err != nil {
			return nil, nil
		}
		view.Name = project.ProjectName
	case "product":
		product, err := odm_model.GetProductByID(ctx, ref.ID)
		if err != nil {
			return nil, nil
		}
		view.Name, view.ProductID = product.ProductName, product.ID
	case "product_version":
		version, err := odm_model.GetProductVersionByID(ctx, ref.ID)
		if err != nil {
			return nil, nil
		}
		view.Name, view.ProductID, view.Label = version.VersionName, version.ProductID, "产品方案"
		if view.Name == "" {
			view.Name = version.VersionCode
		}
	}
	return view, nil
}

// CanReadExecutionRequirement mirrors the work-item detail and follow-up
// authorization, not merely the broader work-item list scope.
func CanReadExecutionRequirement(ctx context.Context, doer *user_model.User, req *odm_model.ProjectRequirement) bool {
	if doer == nil || req == nil || EnsureCanReadRequirement(ctx, doer, req) != nil {
		return false
	}
	if req.ProjectID > 0 {
		return EnsureCanReadProject(ctx, doer, req.ProjectID) == nil
	}
	return req.OwnerID == doer.ID || req.CreatedBy == doer.ID
}

type BusinessTaskSideRow struct {
	ID, RequirementID                    int64
	Title, Status, Assignee, Requirement string
}

// ListBusinessExecutionTasks is called only after the handler authorizes
// its own object. Only the exact persisted pairs, not legacy context or a
// query parameter purporting to be a task ID, select the related tasks.
func ListBusinessExecutionTasks(ctx context.Context, doer *user_model.User, refs ...TaskExecutionRef) ([]BusinessTaskSideRow, error) {
	var result []BusinessTaskSideRow
	seen := make(map[int64]bool)
	for _, ref := range refs {
		if ref.ID <= 0 || taskExecutionSources[ref.Object] == "" {
			continue
		}
		var tasks []*odm_model.ProjectTask
		if err := db.GetEngine(ctx).Where("execution_object = ? AND execution_id = ?", ref.Object, ref.ID).Desc("id").Find(&tasks); err != nil {
			return nil, err
		}
		for _, task := range tasks {
			if seen[task.ID] {
				continue
			}
			seen[task.ID] = true
			allowed, err := CanReadProjectTask(ctx, doer, task)
			if err != nil {
				return nil, err
			}
			if !allowed {
				continue
			}
			row := BusinessTaskSideRow{ID: task.ID, Title: task.TaskTitle, Status: projectTaskStatusLabel(task.TaskStatus)}
			if task.AssigneeID > 0 {
				if user, err := user_model.GetUserByID(ctx, task.AssigneeID); err == nil {
					row.Assignee = user.DisplayName()
				}
			}
			if task.RequirementID > 0 {
				if req, err := odm_model.GetProjectRequirementByID(ctx, task.RequirementID); err == nil && CanReadExecutionRequirement(ctx, doer, req) {
					row.RequirementID, row.Requirement = req.ID, req.Title
				}
			}
			result = append(result, row)
		}
	}
	return result, nil
}

func TaskExecutionAction(cfg *ProcessTaskConfig) string {
	if cfg != nil && cfg.Target != nil {
		return cfg.Target.Action
	}
	return ""
}

// CompleteTaskExecution keeps the business save and task/requirement
// writeback atomic. A sibling task on the same record is never selected by
// this write path: the locked task ID and its saved action select the work.
func CompleteTaskExecution(ctx context.Context, doer *user_model.User, taskID int64, form url.Values) error {
	err := db.WithTx(ctx, func(ctx context.Context) error {
		task := new(odm_model.ProjectTask)
		found, err := db.GetEngine(ctx).ID(taskID).ForUpdate().Get(task)
		if err != nil {
			return err
		}
		if !found {
			return fmt.Errorf("工作任务不存在")
		}
		cfg, err := ParseProcessTaskConfig(task.ProcessConfigJSON)
		if err != nil {
			return err
		}
		action := TaskExecutionAction(cfg)
		if action == "" {
			return fmt.Errorf("任务未配置单据办理动作")
		}
		if err := EnsureCanCompleteProjectTask(ctx, doer, task, nil); err != nil {
			return err
		}
		if !canExecuteProjectTask(task) || !task.IsApproved || task.RequiresMaterialInquiry() {
			return fmt.Errorf("当前状态不允许办理任务")
		}
		if err := EnsureBusinessWritable(ctx, "project_task", task.ID); err != nil {
			return err
		}
		ref := TaskExecutionRef{Object: task.ExecutionObject, ID: task.ExecutionID}
		view, err := ReadTaskExecution(ctx, doer, ref)
		if err != nil {
			return err
		}
		if view == nil || cfg.Target.Object != ref.Object || action != ref.Object+".followup" {
			return fmt.Errorf("办理对象不存在、不可读或与任务配置不符")
		}
		if err := EnsureBusinessWritable(ctx, ref.Object, ref.ID); err != nil {
			return err
		}
		content := strings.TrimSpace(form.Get("content"))
		if content == "" {
			return fmt.Errorf("请填写跟进内容")
		}
		// Preserve the business note as the task result unless the configured
		// completion form provides a separate explicit result.
		if strings.TrimSpace(form.Get(ProcessCompleteTaskPrefix+"result_text")) == "" {
			if _, err := db.GetEngine(ctx).ID(task.ID).Cols("result_text").Update(&odm_model.ProjectTask{ResultText: content}); err != nil {
				return err
			}
			for _, field := range cfg.CompleteTaskFields {
				if field.Key == "result_text" && field.Source == FieldSourceCommon {
					form.Set(ProcessCompleteTaskPrefix+"result_text", content)
				}
			}
		}
		// Validate the original completion snapshot before the follow-up
		// changes the work item's version. Neither write commits on error.
		if HasProcessCompletion(cfg) {
			err = completeProcessTask(ctx, doer, task.ID, cfg, form)
		} else {
			err = completeProjectTaskBy(ctx, doer, task.ID, true)
		}
		if err != nil {
			return err
		}
		switch action {
		case TaskActionLeadFollowup:
			return AppendLeadFollowup(ctx, doer, ref.ID, content)
		case TaskActionRequirementFollowup:
			typeID, _ := strconv.ParseInt(form.Get("followup_type_id"), 10, 64)
			return AddRequirementFollowup(ctx, ref.ID, doer.ID, typeID, form.Get("contacted_at"), form.Get("contact_person"), content, form.Get("next_step"), form.Get("status_after"))
		default:
			return fmt.Errorf("任务办理动作不受支持")
		}
	})
	if err == nil {
		KickBusinessEventDispatch()
	}
	return err
}
