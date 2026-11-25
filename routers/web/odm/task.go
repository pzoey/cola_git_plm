// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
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
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	pageSize := 20
	keyword := ctx.FormTrim("q")
	scope := ctx.FormTrim("scope")
	status := ctx.FormTrim("status")
	if scope == "" {
		scope = "assigned"
	}
	if status == "" {
		if scope == "all" {
			status = "all"
		} else {
			status = "open"
		}
	}

	userID := int64(0)
	if ctx.Doer != nil {
		userID = ctx.Doer.ID
	}

	tasks, total, err := odm_service.ListProjectTasksForUser(ctx, ctx.Doer, odm_service.ProjectTaskListOptions{
		UserID:   userID,
		Scope:    scope,
		Status:   status,
		Keyword:  keyword,
		Page:     page,
		PageSize: pageSize,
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
	ctx.Data["Status"] = status
	ctx.Data["Total"] = total
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()
	ctx.HTML(http.StatusOK, tplFrontTaskList)
}

// TaskNew renders the create-task form.
func TaskNew(ctx *context.Context) {
	if err := loadTaskFormOptions(ctx); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	for _, field := range []struct{ key, form string }{{"FormDescription", "description"}, {"FormWorkGoal", "work_goal"}, {"FormAcceptanceCriteria", "acceptance_criteria"}, {"FormResultText", "result_text"}, {"FormStartedAt", "started_at"}} {
		if ctx.Data[field.key] == nil {
			ctx.Data[field.key] = ctx.FormTrim(field.form)
		}
	}
	if ctx.Data["FormTitle"] == nil {
		ctx.Data["FormTitle"] = ""
	}
	if ctx.Data["FormType"] == nil {
		ctx.Data["FormType"] = odm_model.ProjectTaskTypeWork
	}
	if ctx.Data["FormDueAt"] == nil {
		ctx.Data["FormDueAt"] = ""
	}
	if ctx.Data["FormLeadID"] == nil {
		ctx.Data["FormLeadID"] = ctx.FormInt64("lead_id")
	}
	if ctx.Data["FormProjectID"] == nil {
		ctx.Data["FormProjectID"] = ctx.FormInt64("project_id")
	}
	if ctx.Data["FormProductID"] == nil {
		ctx.Data["FormProductID"] = ctx.FormInt64("product_id")
	}
	if ctx.Data["FormVersionID"] == nil {
		ctx.Data["FormVersionID"] = ctx.FormInt64("product_version_id")
	}
	if leadID, _ := ctx.Data["FormLeadID"].(int64); leadID > 0 && ctx.Data["FormProductID"] == int64(0) {
		if lead, err := odm_service.GetReadableLead(ctx, ctx.Doer, leadID); err == nil {
			if ctx.Data["FormProjectID"] == int64(0) {
				ctx.Data["FormProjectID"] = lead.ProjectID
			}
			if lead.ProductVersionID > 0 {
				if version, err := odm_model.GetProductVersionByID(ctx, lead.ProductVersionID); err == nil {
					ctx.Data["FormVersionID"] = version.ID
					if ctx.Data["FormProductID"] == int64(0) {
						ctx.Data["FormProductID"] = version.ProductID
					}
				}
			}
			ctx.Data["FormLockedLead"] = true
		}
	}
	if ctx.Data["DefaultAssignee"] == nil {
		ctx.Data["DefaultAssignee"] = ctx.Doer.Name
	}
	if ctx.Data["FormLockedProject"] == nil {
		ctx.Data["FormLockedProject"] = ctx.FormInt64("project_id") > 0 && ctx.FormInt64("lead_id") == 0
	}

	ctx.Data["Title"] = "创建任务"
	ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	ctx.HTML(http.StatusOK, tplTaskNew)
}

// TaskCreate creates an ODM work item from the top-nav form.
func TaskCreate(ctx *context.Context) {
	title := ctx.FormTrim("task_title")
	taskType := ctx.FormTrim("task_type")
	dueAt := ctx.FormTrim("due_at")
	leadID := ctx.FormInt64("lead_id")
	projectID := ctx.FormInt64("project_id")
	productID := ctx.FormInt64("product_id")
	versionID := ctx.FormInt64("product_version_id")
	assigneeName := ctx.FormTrim("assignee_name")

	task, err := createManualProjectTask(ctx, title, taskType, dueAt, leadID, projectID, productID, versionID, assigneeName)
	if err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		ctx.Data["FormTitle"] = title
		ctx.Data["FormDescription"] = ctx.FormTrim("description")
		ctx.Data["FormWorkGoal"] = ctx.FormTrim("work_goal")
		ctx.Data["FormAcceptanceCriteria"] = ctx.FormTrim("acceptance_criteria")
		ctx.Data["FormResultText"] = ctx.FormTrim("result_text")
		ctx.Data["FormStartedAt"] = ctx.FormTrim("started_at")
		ctx.Data["FormType"] = taskType
		ctx.Data["FormDueAt"] = dueAt
		ctx.Data["FormLeadID"] = leadID
		ctx.Data["FormProjectID"] = projectID
		ctx.Data["FormProductID"] = productID
		ctx.Data["FormVersionID"] = versionID
		ctx.Data["DefaultAssignee"] = assigneeName
		ctx.Data["FormLockedProject"] = ctx.FormBool("lock_project")
		ctx.Data["FormLockedLead"] = ctx.FormBool("lock_lead")
		TaskNew(ctx)
		return
	}

	reportApprovalStatus(ctx, "任务已创建", task.IsApproved)
	ctx.Redirect(fmt.Sprintf("%s/odm/tasks/%d", setting.AppSubURL, task.ID))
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

	links := make([]*odm_model.ProjectProduct, 0)
	if err := db.GetEngine(ctx).Where("project_id IN (SELECT pt.project_id FROM odm_project_team pt INNER JOIN odm_project_team_member pm ON pm.project_team_id = pt.id WHERE pm.user_id = ?)", ctx.Doer.ID).Find(&links); err != nil {
		return err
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

func createManualProjectTask(
	ctx *context.Context,
	title, taskType, dueAt string,
	leadID, projectID, productID, versionID int64,
	assigneeName string,
) (*odm_model.ProjectTask, error) {
	if title == "" {
		return nil, fmt.Errorf("任务标题不能为空")
	}
	if taskType == "" {
		taskType = odm_model.ProjectTaskTypeWork
	}
	if taskType != odm_model.ProjectTaskTypeWork &&
		taskType != odm_model.ProjectTaskTypeApproval {
		return nil, fmt.Errorf("不支持的任务类型")
	}
	if assigneeName == "" {
		return nil, fmt.Errorf("请选择处理人")
	}

	assignee, err := user_model.GetIndividualUserByName(ctx, assigneeName)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return nil, fmt.Errorf("处理人不存在，请从用户列表中选择")
		}
		return nil, err
	}

	task := &odm_model.ProjectTask{
		TaskTitle:          title,
		Description:        ctx.FormTrim("description"),
		WorkGoal:           ctx.FormTrim("work_goal"),
		AcceptanceCriteria: ctx.FormTrim("acceptance_criteria"),
		ResultText:         ctx.FormTrim("result_text"),
		TaskType:           taskType,
		LeadID:             leadID,
		ProjectID:          projectID,
		ProductID:          productID,
		ProductVersionID:   versionID,
		InitiatorID:        ctx.Doer.ID,
		AssigneeID:         assignee.ID,
		TaskStatus:         odm_model.ProjectTaskStatusPending,
	}

	if dueAt != "" {
		parsed, err := odm_service.ParseDate(dueAt)
		if err != nil {
			return nil, fmt.Errorf("截止日期格式不正确")
		}
		task.DueAt = parsed
	}

	startedAt, err := odm_service.ParseTaskStartedAt(ctx.FormTrim("started_at"))
	if err != nil {
		return nil, err
	}
	task.StartedAt = startedAt
	// The task is built from form fields, so the rendered submit token travels
	// on the context instead of the model.
	taskCtx := odm_service.WithApprovalSubmitToken(ctx, ctx.FormString("submit_token"))
	if err := odm_service.CreateProjectTask(taskCtx, ctx.Doer, task); err != nil {
		return nil, err
	}
	return task, nil
}
