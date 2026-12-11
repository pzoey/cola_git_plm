// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplFrontTaskList templates.TplName = "odm/task_list"
	tplTaskNew       templates.TplName = "odm/task_new"
)

// FrontTaskList is the signed-in work-item list, sourced from odm_project_task.
func FrontTaskList(ctx *context.Context) {
	page := listPageNum(ctx, "page")
	pageSize := resolveListPageSize(ctx, "task")
	scope, keyword := taskListScope(ctx)
	grid := taskGrid(ctx, scope)

	userID := int64(0)
	if ctx.Doer != nil {
		userID = ctx.Doer.ID
	}

	tasks, total, err := odm_service.ListProjectTasksForUser(ctx, ctx.Doer, odm_service.ProjectTaskListOptions{
		UserID:   userID,
		Scope:    scope,
		Status:   "all",
		Keyword:  keyword,
		Page:     page,
		PageSize: pageSize,
		ListSpec: grid.Spec(),
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "工作任务"
	ctx.Data["PageIsODMTasks"] = true
	ctx.Data["Tasks"] = tasks
	ctx.Data["Keyword"] = keyword
	ctx.Data["Scope"] = scope
	ctx.Data["Total"] = total
	publishListPager(ctx, "task", total, page, pageSize)
	batch := publishListTools(ctx, "task", "/odm/tasks", taskBatchActions()...)
	publishListToolbar(ctx, taskToolbar, grid, batch)
	rememberListQuery(ctx, "/odm/tasks", listReturnCookieTasks)
	ctx.HTML(http.StatusOK, tplFrontTaskList)
}

// TaskNew redirects legacy create links to the owning work item. Manual
// tasks are created only from the work-item detail modal.
func TaskNew(ctx *context.Context) {
	requirementID := ctx.FormInt64("requirement_id")
	if requirementID <= 0 {
		ctx.NotFound()
		return
	}
	ctx.Redirect(fmt.Sprintf("%s/odm/work-items/%d?tab=tasks", setting.AppSubURL, requirementID))
}

// loadRequirementTaskModal obtains the action definitions from the work
// item's saved process version, not from independent task categories.
func loadRequirementTaskModal(ctx *context.Context, requirement *odm_model.ProjectRequirement) error {
	_, cfg, err := odm_service.WorkItemTaskDefinitions(ctx, requirement)
	if err != nil {
		return err
	}
	if cfg != nil {
		ctx.Data["RequirementTaskDefinitions"] = cfg.Items
	}
	ctx.Data["RequirementTaskDefaultAssignee"] = ctx.Doer.Name
	ctx.Data["RequirementTaskApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	return nil
}

func setTaskSaveError(ctx *context.Context, err error) {
	ctx.Data["ErrorMsg"] = err.Error()
	var fieldErrs odm_service.FieldErrors
	if errors.As(err, &fieldErrs) {
		ctx.Data["TaskExtFieldErrors"] = fieldErrs
	}
}

// TaskCreate creates an ODM task. It is saved as planned (计划中) and enters
// the assignee's to-do list only after it is formally released.
func TaskCreate(ctx *context.Context) {
	requirementID := ctx.FormInt64("requirement_id")
	req, err := odm_model.GetProjectRequirementByID(ctx, requirementID)
	if err != nil || !odm_service.CanReadExecutionRequirement(ctx, ctx.Doer, req) {
		ctx.NotFound()
		return
	}
	returnPath := requirementPath(requirementID) + "?tab=tasks#odm-requirement-tasks"
	assignee, err := user_model.GetIndividualUserByName(ctx, ctx.FormTrim("assignee_name"))
	if err != nil {
		ctx.Flash.Error("请选择有效的处理人")
		ctx.Redirect(returnPath)
		return
	}
	taskCtx := odm_service.WithApprovalSubmitToken(ctx, ctx.FormString("submit_token"))
	task, err := odm_service.AddWorkItemTask(taskCtx, ctx.Doer, req.ID, ctx.FormTrim("action_key"),
		assignee.ID, ctx.FormTrim("due_at"), ctx.FormTrim("description"))
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		reportApprovalStatus(ctx, "工作任务已提交审批；审批通过后仍为「计划中」，需正式下达后才进入处理人的待办", task.IsApproved)
	}
	ctx.Redirect(returnPath)
}

func loadTaskFormOptions(ctx *context.Context) error {
	projects, _, err := odm_service.ListVisibleProjects(ctx, ctx.Doer, "", "", "", 1, 1000)
	if err != nil {
		return err
	}
	products, _, err := odm_service.ListProducts(ctx, ctx.Doer, "", 1, 1000, "alphabetically")
	if err != nil {
		return err
	}

	productIDs := make([]int64, 0, len(products))
	for _, product := range products {
		productIDs = append(productIDs, product.ID)
	}
	versions, err := odm_service.ListReadableProductVersionsByProductIDs(ctx, ctx.Doer, productIDs)
	if err != nil {
		return err
	}

	// Product links of the opportunities already filtered by the data scope
	// (T33 ORG-03), instead of a separate team-membership SQL.
	links := make([]*odm_model.ProjectProduct, 0)
	if len(projects) > 0 {
		projectIDs := make([]int64, 0, len(projects))
		for _, project := range projects {
			projectIDs = append(projectIDs, project.ID)
		}
		if err := db.GetEngine(ctx).In("project_id", projectIDs).Find(&links); err != nil {
			return err
		}
	}
	productProjects := map[int64][]int64{}
	for _, link := range links {
		productProjects[link.ProductID] = append(productProjects[link.ProductID], link.ProjectID)
	}
	productProjectAttr := map[int64]string{}
	for productID, projectIDs := range productProjects {
		parts := make([]string, 0, len(projectIDs))
		for _, projectID := range projectIDs {
			parts = append(parts, fmt.Sprintf("%d", projectID))
		}
		productProjectAttr[productID] = strings.Join(parts, ",")
	}

	leads, _, err := odm_service.ListLeadsForUser(ctx, ctx.Doer, odm_model.LeadListOptions{Page: 1, PageSize: 1000})
	if err != nil {
		return err
	}
	ctx.Data["Projects"] = projects
	ctx.Data["Products"] = products
	ctx.Data["ProductVersions"] = versions
	ctx.Data["ProductProjectAttr"] = productProjectAttr
	ctx.Data["Leads"] = odm_service.DecorateLeads(ctx, ctx.Doer, leads)
	return nil
}
