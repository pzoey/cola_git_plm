// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
	return
/*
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
	if !loadTaskNewRequirementAndCategory(ctx) {
		return
	}

	ctx.Data["Title"] = "创建任务"
	ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	ctx.HTML(http.StatusOK, tplTaskNew)
*/
}

// requirementTaskTypes returns only enabled task categories explicitly
// permitted by the work item's saved process-template snapshot.
func requirementTaskTypes(ctx *context.Context, requirement *odm_model.ProjectRequirement) ([]*odm_model.TaskType, error) {
	if requirement == nil || requirement.RequirementTypeID <= 0 {
		return nil, fmt.Errorf("工作事项分类无效")
	}
	var template *odm_model.RequirementProcessTemplate
	instance, err := odm_model.GetRequirementProcessInstance(ctx, requirement.ID, 1)
	if err != nil {
		return nil, err
	}
	if instance != nil && instance.TemplateID > 0 {
		template, err = odm_model.GetRequirementProcessTemplateByID(ctx, instance.TemplateID)
	} else {
		template, err = odm_model.GetActiveRequirementProcessTemplate(ctx, requirement.RequirementTypeID)
	}
	if err != nil {
		return nil, err
	}
	if template == nil {
		return []*odm_model.TaskType{}, nil
	}
	config, err := odm_service.ParseProcessTemplateConfig(template.ConfigJSON)
	if err != nil {
		return nil, err
	}
	allowed := make(map[int64]bool, len(config.Items))
	for _, item := range config.Items {
		if item != nil && item.TaskTypeID > 0 {
			allowed[item.TaskTypeID] = true
		}
	}
	all, err := odm_service.ListEnabledTaskTypes(ctx)
	if err != nil {
		return nil, err
	}
	result := make([]*odm_model.TaskType, 0, len(allowed))
	for _, item := range all {
		if item != nil && allowed[item.ID] {
			result = append(result, item)
		}
	}
	return result, nil
}

// loadRequirementTaskModal prepares the minimal manual-task form in the
// work-item detail dialog. The category selector is constrained to the
// work item's process-template snapshot.
func loadRequirementTaskModal(ctx *context.Context, requirement *odm_model.ProjectRequirement) error {
	types, err := requirementTaskTypes(ctx, requirement)
	if err != nil {
		return err
	}
	selected := int64(0)
	if len(types) > 0 {
		selected = types[0].ID
	}
	ctx.Data["RequirementTaskTypes"] = types
	ctx.Data["RequirementTaskExtSections"] = odm_service.TaskExtFormsForNew(ctx, types, selected, nil, nil)
	ctx.Data["RequirementTaskDefaultAssignee"] = ctx.Doer.Name
	ctx.Data["RequirementTaskApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	return nil
}

// loadTaskNewRequirementAndCategory prepares the requirement picker (T04:
// every new task belongs to a requirement) and the task category picker with
// the extension field blocks of each category's active schema.
func loadTaskNewRequirementAndCategory(ctx *context.Context) bool {
	requirementID, _ := ctx.Data["FormRequirementID"].(int64)
	if ctx.Data["FormRequirementID"] == nil {
		requirementID = ctx.FormInt64("requirement_id")
		ctx.Data["FormRequirementID"] = requirementID
		ctx.Data["FormLockedRequirement"] = requirementID > 0
	}
	if locked, _ := ctx.Data["FormLockedRequirement"].(bool); locked && requirementID > 0 {
		requirement, err := odm_model.GetProjectRequirementByID(ctx, requirementID)
		if err != nil || odm_service.EnsureCanReadRequirement(ctx, ctx.Doer, requirement) != nil {
			ctx.NotFound()
			return false
		}
		ctx.Data["FormRequirement"] = requirement
	} else {
		leadID, _ := ctx.Data["FormLeadID"].(int64)
		projectID, _ := ctx.Data["FormProjectID"].(int64)
		options, err := odm_service.ListTaskRequirementOptions(ctx, ctx.Doer, leadID, projectID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return false
		}
		ctx.Data["RequirementOptions"] = options
		newRequirementURL := setting.AppSubURL + "/odm/work-items/new"
		query := url.Values{}
		if leadID > 0 {
			query.Set("lead_id", fmt.Sprintf("%d", leadID))
		}
		if projectID > 0 {
			query.Set("project_id", fmt.Sprintf("%d", projectID))
		}
		if encoded := query.Encode(); encoded != "" {
			newRequirementURL += "?" + encoded
		}
		ctx.Data["NewRequirementURL"] = newRequirementURL
	}

	types, err := odm_service.ListEnabledTaskTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	selected, _ := ctx.Data["FormTaskTypeID"].(int64)
	if selected <= 0 {
		for _, typ := range types {
			if typ.Code == odm_model.ProjectTaskTypeWork {
				selected = typ.ID
			}
		}
		if selected <= 0 && len(types) > 0 {
			selected = types[0].ID
		}
	}
	var posted url.Values
	if ctx.Req.Method == http.MethodPost {
		posted = ctx.Req.PostForm
	}
	fieldErrs, _ := ctx.Data["TaskExtFieldErrors"].(odm_service.FieldErrors)
	ctx.Data["TaskTypes"] = types
	ctx.Data["FormTaskTypeID"] = selected
	ctx.Data["TaskExtSections"] = odm_service.TaskExtFormsForNew(ctx, types, selected, posted, fieldErrs)
	return true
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
	title := ctx.FormTrim("task_title")
	taskType := ctx.FormTrim("task_type")
	dueAt := ctx.FormTrim("due_at")
	leadID := ctx.FormInt64("lead_id")
	projectID := ctx.FormInt64("project_id")
	productID := ctx.FormInt64("product_id")
	versionID := ctx.FormInt64("product_version_id")
	assigneeName := ctx.FormTrim("assignee_name")

	requirementID := ctx.FormInt64("requirement_id")
	taskTypeID := ctx.FormInt64("task_type_id")
	requirement, reqErr := odm_model.GetProjectRequirementByID(ctx, requirementID)
	if reqErr != nil || odm_service.EnsureCanReadRequirement(ctx, ctx.Doer, requirement) != nil {
		ctx.NotFound()
		return
	}
	allowedTypes, typeErr := requirementTaskTypes(ctx, requirement)
	if typeErr != nil {
		ctx.ServerErrorAuto(typeErr)
		return
	}
	typeAllowed := false
	for _, allowed := range allowedTypes {
		if allowed.ID == taskTypeID {
			typeAllowed = true
			break
		}
	}
	if !typeAllowed {
		setTaskSaveError(ctx, fmt.Errorf("当前工作事项不允许使用所选任务分类，请刷新页面后重试"))
		ctx.Data["FormRequirementID"] = requirementID
		ctx.Data["FormLockedRequirement"] = true
		ctx.Data["FormTaskTypeID"] = taskTypeID
		TaskNew(ctx)
		return
	}
	task, err := createManualProjectTask(ctx, title, taskType, dueAt, leadID, projectID, productID, versionID, assigneeName)
	if err != nil {
		setTaskSaveError(ctx, err)
		ctx.Data["FormRequirementID"] = requirementID
		ctx.Data["FormLockedRequirement"] = ctx.FormBool("lock_requirement")
		ctx.Data["FormTaskTypeID"] = taskTypeID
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

	reportApprovalStatus(ctx, "任务已保存为「计划中」，确认负责人和时间后请正式下达", task.IsApproved)
	if ctx.FormBool("lock_requirement") {
		ctx.Redirect(fmt.Sprintf("%s/odm/work-items/%d?tab=tasks#odm-requirement-tasks", setting.AppSubURL, task.RequirementID))
		return
	}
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
	if ctx.FormInt64("requirement_id") <= 0 {
		return nil, fmt.Errorf("任务必须关联一个需求，请先选择或新建需求")
	}
	if ctx.FormInt64("task_type_id") <= 0 && taskType == "" {
		return nil, fmt.Errorf("请选择任务分类")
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
		TaskTypeID:         ctx.FormInt64("task_type_id"),
		RequirementID:      ctx.FormInt64("requirement_id"),
		LeadID:             leadID,
		ProjectID:          projectID,
		ProductID:          productID,
		ProductVersionID:   versionID,
		InitiatorID:        ctx.Doer.ID,
		AssigneeID:         assignee.ID,
		TaskStatus:         odm_model.ProjectTaskStatusPlanned,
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
	if err := odm_service.CreateProjectTaskWithExt(taskCtx, ctx.Doer, task, ctx.Req.PostForm); err != nil {
		return nil, err
	}
	return task, nil
}
