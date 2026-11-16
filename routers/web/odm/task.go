// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"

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

	tasks, total, err := odm_service.ListProjectTasks(ctx, odm_service.ProjectTaskListOptions{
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

	ctx.Data["Title"] = "工作事项"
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

	if ctx.Data["FormTitle"] == nil {
		ctx.Data["FormTitle"] = ""
	}
	if ctx.Data["FormType"] == nil {
		ctx.Data["FormType"] = odm_model.ProjectTaskTypeWork
	}
	if ctx.Data["FormDueAt"] == nil {
		ctx.Data["FormDueAt"] = ""
	}
	if ctx.Data["FormProjectID"] == nil {
		ctx.Data["FormProjectID"] = ctx.FormInt64("project_id")
	}
	if ctx.Data["FormProductID"] == nil {
		ctx.Data["FormProductID"] = ctx.FormInt64("product_id")
	}
	if ctx.Data["DefaultAssignee"] == nil {
		ctx.Data["DefaultAssignee"] = ctx.Doer.Name
	}

	ctx.Data["Title"] = "创建任务"
	ctx.HTML(http.StatusOK, tplTaskNew)
}

// TaskCreate creates an ODM work item from the top-nav form.
func TaskCreate(ctx *context.Context) {
	title := ctx.FormTrim("task_title")
	taskType := ctx.FormTrim("task_type")
	dueAt := ctx.FormTrim("due_at")
	projectID := ctx.FormInt64("project_id")
	productID := ctx.FormInt64("product_id")
	assigneeName := ctx.FormTrim("assignee_name")

	if err := createManualProjectTask(ctx, title, taskType, dueAt, projectID, productID, assigneeName); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + "/odm/tasks/new")
		return
	}

	ctx.Flash.Success("任务已创建")
	ctx.Redirect(setting.AppSubURL + "/odm/tasks?scope=initiated&status=open")
}

func loadTaskFormOptions(ctx *context.Context) error {
	projects, _, err := odm_model.ListProjects(ctx, "", "", 1, 1000)
	if err != nil {
		return err
	}
	products, _, err := odm_service.ListProducts(ctx, ctx.Doer, "", 1, 1000, "alphabetically")
	if err != nil {
		return err
	}
	ctx.Data["Projects"] = projects
	ctx.Data["Products"] = products
	return nil
}

func createManualProjectTask(
	ctx *context.Context,
	title, taskType, dueAt string,
	projectID, productID int64,
	assigneeName string,
) error {
	if title == "" {
		return fmt.Errorf("任务标题不能为空")
	}
	if taskType == "" {
		taskType = odm_model.ProjectTaskTypeWork
	}
	if taskType != odm_model.ProjectTaskTypeWork &&
		taskType != odm_model.ProjectTaskTypeApproval {
		return fmt.Errorf("不支持的任务类型")
	}
	if projectID <= 0 && productID <= 0 {
		return fmt.Errorf("请至少选择一个关联项目或关联产品")
	}
	if assigneeName == "" {
		return fmt.Errorf("请选择处理人")
	}

	assignee, err := user_model.GetIndividualUserByName(ctx, assigneeName)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return fmt.Errorf("处理人不存在，请从用户列表中选择")
		}
		return err
	}

	var businessType string
	var businessID int64

	if projectID > 0 {
		if _, err := odm_model.GetProjectByID(ctx, projectID); err != nil {
			return err
		}
		businessType = "project"
		businessID = projectID
	}

	if productID > 0 {
		if _, err := odm_service.GetProduct(ctx, ctx.Doer, productID); err != nil {
			return fmt.Errorf("关联产品不存在，或没有读取权限")
		}
		if businessType == "" {
			businessType = "product"
			businessID = productID
		}
	}

	task := &odm_model.ProjectTask{
		TaskTitle:    title,
		TaskType:     taskType,
		ProductID:    productID,
		BusinessType: businessType,
		BusinessID:   businessID,
		InitiatorID:  ctx.Doer.ID,
		AssigneeID:   assignee.ID,
		TaskStatus:   odm_model.ProjectTaskStatusPending,
	}

	if dueAt != "" {
		parsed, err := odm_service.ParseDate(dueAt)
		if err != nil {
			return fmt.Errorf("截止日期格式不正确")
		}
		task.DueAt = parsed
	}

	return odm_service.CreateProjectTask(ctx, task)
}
