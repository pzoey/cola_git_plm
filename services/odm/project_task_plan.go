// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// T04 separates planning from execution:
//
//	planned (计划中)  -> arranged on a requirement; assignee and times may be
//	                    adjusted; not in anyone's to-do list.
//	pending (待处理)  -> released; shows up in the assignee's to-do list.
//	in_progress / completed / rejected / cancelled keep their meaning.
//
// A planned task may also be cancelled. Released tasks never go back to
// planned.

// loadTaskRequirement loads the requirement a new task (or a historical task
// being linked) belongs to and checks the doer may read it.
func loadTaskRequirement(ctx context.Context, doer *user_model.User, requirementID int64) (*odm_model.ProjectRequirement, error) {
	if requirementID <= 0 {
		return nil, fmt.Errorf("任务必须关联一个需求，请先选择或新建需求")
	}
	requirement, err := odm_model.GetProjectRequirementByID(ctx, requirementID)
	if err != nil {
		return nil, fmt.Errorf("所选工作事项不存在")
	}
	// T34: the lead review submission reads the initial work item it just
	// wrote in the same transaction; ordinary callers keep the read check.
	if !leadReviewTrustsRequirement(ctx, requirement) {
		if err := EnsureCanReadRequirement(ctx, doer, requirement); err != nil {
			return nil, fmt.Errorf("无权访问所选工作事项")
		}
	}
	if requirement.Status == odm_model.RequirementStatusClosed {
		return nil, fmt.Errorf("需求已关闭，不能再添加任务")
	}
	return requirement, nil
}

// ensureTaskMatchesRequirement keeps the optional task context consistent
// with the requirement: the same opportunity and the same customer.
func ensureTaskMatchesRequirement(ctx context.Context, doer *user_model.User, task *odm_model.ProjectTask, requirement *odm_model.ProjectRequirement) error {
	if task.ProjectID > 0 && requirement.ProjectID > 0 && task.ProjectID != requirement.ProjectID {
		return fmt.Errorf("任务所属机会点必须与需求一致")
	}
	if task.LeadID > 0 {
		lead, err := getLeadForFill(ctx, doer, task.LeadID)
		if err != nil {
			return fmt.Errorf("关联线索无效：%w", err)
		}
		if lead.CustomerID > 0 && requirement.CustomerID > 0 && lead.CustomerID != requirement.CustomerID {
			return fmt.Errorf("线索与需求不属于同一客户")
		}
	}
	if task.ProjectID > 0 && requirement.ProjectID == 0 {
		project, err := odm_model.GetProjectByID(ctx, task.ProjectID)
		if err == nil && project.CustomerID > 0 && requirement.CustomerID > 0 && project.CustomerID != requirement.CustomerID {
			return fmt.Errorf("机会点与需求不属于同一客户")
		}
	}
	return nil
}

// applyRequirementToTask checks the context and lets a task without an
// opportunity inherit the requirement's opportunity.
func applyRequirementToTask(ctx context.Context, doer *user_model.User, task *odm_model.ProjectTask, requirement *odm_model.ProjectRequirement) error {
	task.RequirementID = requirement.ID
	if err := ensureTaskMatchesRequirement(ctx, doer, task, requirement); err != nil {
		return err
	}
	if task.ProjectID == 0 && requirement.ProjectID > 0 {
		task.ProjectID = requirement.ProjectID
	}
	return nil
}

// validateTaskContext accepts a task that only belongs to a requirement; any
// lead, opportunity or product it names is still validated.
func validateTaskContext(ctx context.Context, doer *user_model.User, requirementID, leadID, projectID, productID, versionID int64) error {
	if requirementID > 0 && leadID <= 0 && projectID <= 0 && productID <= 0 {
		if versionID > 0 {
			return fmt.Errorf("选择产品版本时必须指定产品")
		}
		return nil
	}
	return validateProjectTaskRelations(ctx, doer, leadID, projectID, productID, versionID)
}

// CanReleaseProjectTask reports whether the doer may release tasks of the
// requirement: its owner, the task initiator or a site administrator.
func CanReleaseProjectTask(doer *user_model.User, task *odm_model.ProjectTask, requirement *odm_model.ProjectRequirement) bool {
	if doer == nil || task == nil || requirement == nil {
		return false
	}
	return doer.IsAdmin || doer.ID == requirement.OwnerID || doer.ID == task.InitiatorID
}

// ReleaseProjectTask formally releases a planned task: it checks the
// permission, the approval state of the task and its requirement, the
// assignee and the stored extension fields, then moves the task to pending so
// it appears in the assignee's to-do list.
func ReleaseProjectTask(ctx context.Context, doer *user_model.User, taskID int64) error {
	if doer == nil || doer.ID <= 0 {
		return fmt.Errorf("当前用户无效")
	}
	var released *odm_model.ProjectTask
	err := db.WithTx(ctx, func(ctx context.Context) error {
		task, err := GetProjectTaskByID(ctx, taskID)
		if err != nil {
			return err
		}
		if task.TaskStatus != odm_model.ProjectTaskStatusPlanned {
			return fmt.Errorf("只有计划中的任务可以下达")
		}
		if task.RequirementID <= 0 {
			return fmt.Errorf("任务未关联工作事项，不能下达")
		}
		requirement, err := odm_model.GetProjectRequirementByID(ctx, task.RequirementID)
		if err != nil {
			return fmt.Errorf("任务所属工作事项不存在")
		}
		if !CanReleaseProjectTask(doer, task, requirement) {
			return fmt.Errorf("只有工作事项负责人、任务发起人或管理员可以下达任务")
		}
		// The requirement must be approved first; this takes precedence over
		// the task's own approval and its start conditions.
		approved, err := IsRequirementApprovedForRelease(ctx, requirement)
		if err != nil {
			return err
		}
		if !approved {
			return errors.New(RequirementNotApprovedForRelease)
		}
		if err := ensureApprovedForRelease(ctx, "project_task", task.ID, task.IsApproved, "任务"); err != nil {
			return err
		}
		if err := EnsureCanReadRequirement(ctx, doer, requirement); err != nil {
			return fmt.Errorf("无权访问任务所属需求")
		}
		if requirement.Status == odm_model.RequirementStatusClosed {
			return fmt.Errorf("需求已关闭，不能下达任务")
		}
		assignee, err := user_model.GetUserByID(ctx, task.AssigneeID)
		if err != nil {
			return fmt.Errorf("请先为任务指定有效的处理人")
		}
		if !assignee.IsActive || assignee.ProhibitLogin || assignee.IsOrganization() {
			return fmt.Errorf("处理人账号不可用，请先调整处理人")
		}
		if task.SchemaVersion > 0 {
			doc, err := TaskSchemaDocument(ctx, task)
			if err != nil {
				return fieldConfigError(fmt.Errorf("读取任务分类 Schema 失败：%w", err))
			}
			if _, err := doc.ValidateData(decodeRequirementExt(task.ExtJSON)); err != nil {
				return fmt.Errorf("任务资料不完整，请先编辑任务：%w", err)
			}
		}
		// T07: start conditions of a generated action item are evaluated
		// against the current requirement on every release.
		check, err := EvaluateTaskStartConditions(ctx, task, requirement)
		if err != nil {
			return err
		}
		if !check.Ready {
			return fmt.Errorf("启动条件未满足，暂不能下达：%s", check.UnmetText())
		}

		before := *task
		now := time.Now()
		task.TaskStatus = odm_model.ProjectTaskStatusPending
		task.ReleasedAt, task.ReleasedBy, task.UpdatedAt = now, doer.ID, now
		affected, err := db.GetEngine(ctx).
			Where("id = ? AND task_status = ?", task.ID, odm_model.ProjectTaskStatusPlanned).
			Cols("task_status", "released_at", "released_by", "updated_at").
			Update(task)
		if err != nil {
			return fmt.Errorf("下达任务失败: %w", err)
		}
		if affected == 0 {
			return fmt.Errorf("任务状态已变化，请刷新后重试")
		}
		if err := RecordBusinessChange(ctx, BusinessChangeRequest{
			BusinessType: "project_task",
			BusinessID:   task.ID,
			Operation:    odm_model.BusinessChangeUpdate,
			Operator:     doer,
			Before:       &before,
			After:        task,
		}); err != nil {
			return err
		}
		released = task
		return nil
	})
	if err != nil {
		return err
	}
	notifyReleasedProjectTask(ctx, doer, released)
	return nil
}

// RequirementNotApprovedForRelease is shown instead of the release button while
// the task's requirement is not approved.
const RequirementNotApprovedForRelease = "需求未审批通过，暂不能下达"

// IsRequirementApprovedForRelease reports whether tasks of the requirement may
// be released: it has taken effect and has no running approval.
func IsRequirementApprovedForRelease(ctx context.Context, requirement *odm_model.ProjectRequirement) (bool, error) {
	if requirement == nil || !requirement.IsApproved {
		return false, nil
	}
	pending, err := odm_model.GetPendingApprovalInstanceByBusiness(ctx, "requirement", requirement.ID)
	if err != nil {
		return false, err
	}
	return pending == nil, nil
}

// ensureApprovedForRelease blocks release while the record has not taken
// effect or still has a running approval.
func ensureApprovedForRelease(ctx context.Context, businessType string, businessID int64, isApproved bool, label string) error {
	pending, err := odm_model.GetPendingApprovalInstanceByBusiness(ctx, businessType, businessID)
	if err != nil {
		return err
	}
	if pending != nil {
		return fmt.Errorf("%s有进行中的审批，审批通过后才能下达", label)
	}
	if !isApproved {
		return fmt.Errorf("%s尚未生效（审批未通过），不能下达", label)
	}
	return nil
}

// RequirementTaskItem is one action item on the requirement detail page.
type RequirementTaskItem struct {
	*ProjectTaskItem
	CanRelease bool
	// RequirementNotApproved hides the release button: the requirement is not
	// approved yet, which takes precedence over the start conditions.
	RequirementNotApproved bool
	// StartCheck is the start condition evaluation of a planned action item
	// generated from a template (T07); nil for other tasks.
	StartCheck *ProcessStartCheck
	// ProcessTitle is the template item the task was generated from.
	ProcessTitle string
}

// ListRequirementTasks returns the tasks of a requirement, oldest first, with
// whether the doer may release each planned one.
func ListRequirementTasks(ctx context.Context, doer *user_model.User, requirement *odm_model.ProjectRequirement) ([]*RequirementTaskItem, error) {
	items, _, err := ListRequirementTasksPage(ctx, doer, requirement, 0, 0)
	return items, err
}

// CountRequirementTasks counts the tasks ListRequirementTasks returns.
func CountRequirementTasks(ctx context.Context, requirementID int64) (int64, error) {
	if requirementID <= 0 {
		return 0, nil
	}
	total, err := db.GetEngine(ctx).Where("work_item_id = ?", requirementID).Count(new(odm_model.ProjectTask))
	if err != nil {
		return 0, fmt.Errorf("统计需求任务失败: %w", err)
	}
	return total, nil
}

// ListRequirementTasksPage is ListRequirementTasks limited to one page (T16:
// the「行动项」tab of the requirement detail). page or pageSize <= 0 returns
// every task. The total counts all tasks of the requirement.
func ListRequirementTasksPage(ctx context.Context, doer *user_model.User, requirement *odm_model.ProjectRequirement, page, pageSize int) ([]*RequirementTaskItem, int64, error) {
	if requirement == nil || requirement.ID <= 0 {
		return nil, 0, nil
	}
	tasks := make([]*odm_model.ProjectTask, 0)
	sess := db.GetEngine(ctx).Where("work_item_id = ?", requirement.ID).Asc("created_at", "id")
	if page > 0 && pageSize > 0 {
		sess = sess.Limit(pageSize, (page-1)*pageSize)
	}
	if err := sess.Find(&tasks); err != nil {
		return nil, 0, fmt.Errorf("查询需求任务失败: %w", err)
	}
	total := int64(len(tasks))
	if page > 0 && pageSize > 0 {
		var err error
		total, err = CountRequirementTasks(ctx, requirement.ID)
		if err != nil {
			return nil, 0, err
		}
	}
	items, err := decorateProjectTasks(ctx, tasks)
	if err != nil {
		return nil, 0, err
	}
	approved, err := IsRequirementApprovedForRelease(ctx, requirement)
	if err != nil {
		return nil, 0, err
	}
	result := make([]*RequirementTaskItem, 0, len(items))
	for _, item := range items {
		row := &RequirementTaskItem{
			ProjectTaskItem:        item,
			CanRelease:             item.TaskStatus == odm_model.ProjectTaskStatusPlanned && CanReleaseProjectTask(doer, item.ProjectTask, requirement),
			RequirementNotApproved: !approved,
		}
		if item.ProcessConfigJSON != "" {
			if cfg, err := ParseProcessTaskConfig(item.ProcessConfigJSON); err == nil && cfg != nil {
				row.ProcessTitle = fmt.Sprintf("模板 v%d · %s", cfg.TemplateVersion, cfg.Title)
			}
		}
		// Only planned tasks are evaluated; started or finished tasks keep
		// their state whatever the requirement fields become.
		if item.TaskStatus == odm_model.ProjectTaskStatusPlanned {
			check, err := EvaluateTaskStartConditions(ctx, item.ProjectTask, requirement)
			if err != nil {
				return nil, 0, err
			}
			if check.HasConditions {
				row.StartCheck = check
			}
		}
		result = append(result, row)
	}
	return result, total, nil
}

// ListTaskRequirementOptions returns the open requirements a new task may
// belong to: those linked to the lead, those of the opportunity, or else all
// requirements the doer can read.
func ListTaskRequirementOptions(ctx context.Context, doer *user_model.User, leadID, projectID int64) ([]*odm_model.ProjectRequirement, error) {
	var candidates []*odm_model.ProjectRequirement
	var err error
	switch {
	case leadID > 0:
		candidates, err = odm_model.ListRequirementsByLead(ctx, leadID)
	case projectID > 0:
		candidates, _, err = odm_model.ListRequirementsForOpportunity(ctx, projectID, nil, 1, 500)
	default:
		candidates, _, err = ListProjectRequirementsForUser(ctx, doer, odm_model.RequirementListOptions{Page: 1, PageSize: 500})
	}
	if err != nil {
		return nil, err
	}
	result := make([]*odm_model.ProjectRequirement, 0, len(candidates))
	for _, item := range candidates {
		if item.Status == odm_model.RequirementStatusClosed {
			continue
		}
		if leadID > 0 || projectID > 0 {
			ok, err := CanReadData(ctx, doer, "requirement", item.ID)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
		}
		result = append(result, item)
	}
	return result, nil
}
