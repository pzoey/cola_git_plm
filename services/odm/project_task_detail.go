package odm

import (
	"context"
	"fmt"
	"strings"

	odm_model "gitea.dev/models/odm"
)

// ProjectTaskDetailData is the data needed to render a task detail page.
type ProjectTaskDetailData struct {
	Task           *odm_model.ProjectTask
	View           *ProjectTaskItem
	Project        *odm_model.Project
	Issues         []*ProjectTaskIssueView
	IssueSummary   *ProjectTaskIssueSummary
	CanMutate      bool
	CanCreateIssue bool
	// CanComplete is false for planned tasks: they must be released first.
	CanComplete bool
	// Requirement is the requirement the task belongs to (nil for a
	// historical task that is not linked yet).
	Requirement  *odm_model.ProjectRequirement
	CategoryName string
	Ext          *RequirementExtView
}

// GetProjectTaskDetail loads a task and the related display data.
func GetProjectTaskDetail(
	ctx context.Context,
	taskID int64,
) (*ProjectTaskDetailData, error) {
	task, err := GetProjectTaskByID(ctx, taskID)
	if err != nil {
		return nil, err
	}

	items, err := decorateProjectTasks(ctx, []*odm_model.ProjectTask{task})
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, fmt.Errorf("ODM任务不存在")
	}

	summary, err := GetProjectTaskIssueSummary(ctx, task.ID)
	if err != nil {
		return nil, err
	}
	issues, err := ListProjectTaskIssues(ctx, task.ID)
	if err != nil {
		return nil, err
	}

	data := &ProjectTaskDetailData{
		Task:         task,
		View:         items[0],
		Issues:       issues,
		IssueSummary: summary,
		CanMutate:    canMutateProjectTask(task),
	}
	data.CanComplete = canExecuteProjectTask(task)
	data.CanCreateIssue = data.CanComplete && task.ProductID > 0
	data.CategoryName = TaskCategoryName(ctx, task)
	data.Ext = TaskExtForDisplay(ctx, task)
	if task.RequirementID > 0 {
		if requirement, err := odm_model.GetProjectRequirementByID(ctx, task.RequirementID); err == nil {
			data.Requirement = requirement
		}
	}

	if task.ProjectID > 0 {
		project, err := odm_model.GetProjectByID(ctx, task.ProjectID)
		if err != nil {
			if !strings.Contains(err.Error(), "不存在") && !strings.Contains(err.Error(), "无效") {
				return nil, err
			}
		} else {
			data.Project = project
		}
	}
	return data, nil
}

func canMutateProjectTask(task *odm_model.ProjectTask) bool {
	if task == nil {
		return false
	}
	switch task.TaskStatus {
	case odm_model.ProjectTaskStatusPlanned, odm_model.ProjectTaskStatusPending, odm_model.ProjectTaskStatusInProgress:
		return true
	default:
		return false
	}
}

// canExecuteProjectTask reports whether the task is released and open, so it
// can be completed or get engineering issues.
func canExecuteProjectTask(task *odm_model.ProjectTask) bool {
	if task == nil {
		return false
	}
	return task.TaskStatus == odm_model.ProjectTaskStatusPending || task.TaskStatus == odm_model.ProjectTaskStatusInProgress
}
