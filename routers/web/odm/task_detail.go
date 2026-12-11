package odm

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplTaskDetail templates.TplName = "odm/task_detail"
	tplTaskEdit   templates.TplName = "odm/task_edit"
	tplTaskAssign templates.TplName = "odm/task_assign"
)

func taskDetailPath(taskID int64) string {
	return fmt.Sprintf("%s/odm/tasks/%d", setting.AppSubURL, taskID)
}

func loadTaskDetail(ctx *context.Context) *odm_service.ProjectTaskDetailData {
	taskID := ctx.PathParamInt64("id")
	task, err := odm_service.GetProjectTaskByID(ctx, taskID)
	if err != nil {
		ctx.NotFound()
		return nil
	}
	if task.ProjectID > 0 {
		if !requireProjectMembership(ctx, task.ProjectID) {
			return nil
		}
	} else if err := odm_service.EnsureProjectTaskDataVisible(ctx, ctx.Doer, task.ID); err != nil {
		// Tasks without an opportunity (lead-only or requirement-only, T04)
		// use the task data scope, which includes requirement visibility.
		ctx.NotFound()
		return nil
	}
	detail, err := odm_service.GetProjectTaskDetail(ctx, taskID)
	if err != nil {
		if strings.Contains(err.Error(), "不存在") || strings.Contains(err.Error(), "无效") {
			ctx.NotFound()
			return nil
		}
		ctx.ServerErrorAuto(err)
		return nil
	}
	return detail
}

func assignTaskPageData(ctx *context.Context, detail *odm_service.ProjectTaskDetailData) {
	tab := ctx.FormTrim("tab")
	switch tab {
	case "info", "workspaces", "records":
	default:
		tab = "info"
	}
	ctx.Data["Title"] = detail.Task.TaskTitle
	ctx.Data["PageIsODMTasks"] = true
	ctx.Data["Task"] = detail.Task
	ctx.Data["TaskView"] = detail.View
	ctx.Data["Project"] = detail.Project
	ctx.Data["Issues"] = detail.Issues
	ctx.Data["IssueSummary"] = detail.IssueSummary
	ctx.Data["CanMutate"] = detail.CanMutate
	ctx.Data["CanCreateIssue"] = detail.CanCreateIssue
	// Completing needs the right state and the doer's own permission: the
	// assignee or an administrator who can read the task's requirement.
	ctx.Data["CanComplete"] = detail.CanComplete &&
		odm_service.CanCompleteProjectTask(ctx, ctx.Doer, detail.Task, detail.Requirement)
	if odm_service.CanReadExecutionRequirement(ctx, ctx.Doer, detail.Requirement) {
		ctx.Data["TaskRequirement"] = detail.Requirement
	}
	// T09: the material and BOM lines a material inquiry task was generated from.
	sourceMaterial := odm_service.GetTaskSourceMaterial(ctx, ctx.Doer, detail.Task)
	ctx.Data["TaskSourceMaterial"] = sourceMaterial
	assignTaskInquiryState(ctx, detail.Task, sourceMaterial)
	if sourceMaterial != nil && detail.Task.RequiresMaterialInquiry() && detail.Task.MaterialInquiryID == 0 &&
		detail.Task.IsApproved && detail.Task.AssigneeID == ctx.Doer.ID &&
		detail.Requirement != nil && detail.Requirement.Status != odm_model.RequirementStatusClosed &&
		(detail.Task.TaskStatus == odm_model.ProjectTaskStatusPending || detail.Task.TaskStatus == odm_model.ProjectTaskStatusInProgress) {
		approved, _ := odm_service.IsRequirementApprovedForRelease(ctx, detail.Requirement)
		ctx.Data["CanStartTaskInquiry"] = approved
	}
	ctx.Data["TaskCategoryName"] = detail.CategoryName
	ctx.Data["TaskExt"] = detail.Ext
	ctx.Data["IsTaskPlanned"] = detail.Task.TaskStatus == odm_model.ProjectTaskStatusPlanned
	ctx.Data["CanReleaseTask"] = detail.Task.TaskStatus == odm_model.ProjectTaskStatusPlanned &&
		odm_service.CanReleaseProjectTask(ctx.Doer, detail.Task, detail.Requirement)
	// An unapproved requirement blocks release before the start conditions:
	// the button is not rendered and the reason is shown instead.
	if detail.Task.TaskStatus == odm_model.ProjectTaskStatusPlanned && detail.Requirement != nil {
		// On a lookup error the button stays hidden; the server checks again.
		approved, _ := odm_service.IsRequirementApprovedForRelease(ctx, detail.Requirement)
		ctx.Data["TaskRequirementNotApproved"] = !approved
	}
	ctx.Data["ActiveTab"] = tab
	assignTaskProcessData(ctx, detail)
	assignTaskExecution(ctx, detail)
	ctx.Data["WorkspaceHistory"] = []odm_service.WorkspaceHistoryItem{}
	if ctx.Data["IssueTitle"] == nil {
		ctx.Data["IssueTitle"] = ""
	}
	if ctx.Data["IssueContent"] == nil {
		ctx.Data["IssueContent"] = ""
	}
	if ctx.Data["IssueAssignee"] == nil && ctx.Doer != nil {
		ctx.Data["IssueAssignee"] = ctx.Doer.Name
	}
}

// assignTaskInquiryState sets the display-only inquiry state of a task.
// TaskInquiryReady mirrors ensureTaskInquiryCompleted; it gates task completion.
func assignTaskInquiryState(ctx *context.Context, task *odm_model.ProjectTask, view *odm_service.TaskSourceMaterialView) {
	ready := false
	label := ""
	if task != nil && task.RequiresMaterialInquiry() {
		var inquiry *odm_model.MaterialInquiry
		if view != nil {
			inquiry = view.Inquiry
		}
		switch {
		case task.MaterialInquiryID == 0:
			label = "请先从本任务发起询价并完成报价"
		case inquiry == nil:
			label = "关联的询价单无法读取"
		case inquiry.Status == odm_model.MaterialInquiryCompleted && inquiry.EffectiveQuoteID > 0:
			ready = true
			label = "询价已完成，可以完成任务"
		case inquiry.Status == odm_model.MaterialInquiryCompleted:
			label = "尚未选定有效单价"
		case inquiry.Effective != nil:
			label = "已选定有效单价，待完成询价单"
		case len(inquiry.Latest) > 0:
			label = "尚未选定有效单价"
		default:
			label = "询价进行中"
		}
	}
	ctx.Data["TaskInquiryReady"] = ready
	ctx.Data["TaskInquiryStateLabel"] = label
}

func TaskStartMaterialInquiry(ctx *context.Context) {
	taskID := ctx.PathParamInt64("id")
	task, err := odm_service.GetProjectTaskByID(ctx, taskID)
	if err != nil || odm_service.EnsureCanReadProjectTask(ctx, ctx.Doer, task) != nil {
		ctx.NotFound()
		return
	}
	inquiryID, err := odm_service.StartTaskMaterialInquiry(ctx, ctx.Doer, taskID)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(taskDetailPath(taskID))
		return
	}
	ctx.Redirect(inquiryDetailURL(inquiryID, inquiryReturnQuery{From: inquiryReturnTask, TaskID: taskID}))
}

// assignTaskProcessData adds the T07 action item data: the template source,
// the start condition check of a planned task and the completion form.
func assignTaskProcessData(ctx *context.Context, detail *odm_service.ProjectTaskDetailData) {
	cfg, err := odm_service.ParseProcessTaskConfig(detail.Task.ProcessConfigJSON)
	if err != nil {
		ctx.Data["TaskProcessError"] = err.Error()
		return
	}
	ctx.Data["TaskProcess"] = cfg
	if cfg == nil {
		return
	}
	if detail.Task.TaskStatus == odm_model.ProjectTaskStatusPlanned {
		check, err := odm_service.EvaluateTaskStartConditions(ctx, detail.Task, detail.Requirement)
		if err != nil {
			ctx.Data["TaskProcessError"] = err.Error()
		} else if check.HasConditions {
			ctx.Data["TaskStartCheck"] = check
		}
	}
	// The completion form shows requirement values, so it is rendered only
	// for a doer who may complete the task and read its requirement.
	canComplete, _ := ctx.Data["CanComplete"].(bool)
	inquiryReady, _ := ctx.Data["TaskInquiryReady"].(bool)
	if canComplete && (!detail.Task.RequiresMaterialInquiry() || inquiryReady) && odm_service.HasProcessCompletion(cfg) {
		posted, _ := ctx.Data["TaskCompletionPosted"].(url.Values)
		failure, _ := ctx.Data["TaskCompletionError"].(*odm_service.TaskCompletionError)
		form, err := odm_service.BuildTaskCompletionForm(ctx, detail.Task, detail.Requirement, posted, failure)
		if err != nil {
			ctx.Data["TaskProcessError"] = err.Error()
		} else {
			ctx.Data["TaskCompletion"] = form
		}
	}
}

// TaskDetail renders the ODM task detail page.
func TaskDetail(ctx *context.Context) {
	detail := loadTaskDetail(ctx)
	if detail == nil {
		return
	}
	// Opening the task reads its in-app task notices (bell count follows).
	odm_service.MarkODMTaskNoticesRead(ctx, ctx.Doer.ID, detail.Task.ID)
	renderTaskDetail(ctx, detail)
}

func renderTaskDetail(ctx *context.Context, detail *odm_service.ProjectTaskDetailData) {
	assignListReturnURL(ctx, "/odm/tasks", listReturnCookieTasks)
	assignTaskPageData(ctx, detail)
	history, err := odm_service.TaskWorkspaceHistory(ctx, ctx.Doer, detail.Task.ID)
	if err != nil {
		if !errors.Is(err, odm_service.ErrDataScopeDenied) {
			ctx.ServerErrorAuto(err)
			return
		}
		// The page itself is already authorized by loadTaskDetail; a denied
		// history panel just stays empty instead of failing the whole page.
		history = []odm_service.WorkspaceHistoryItem{}
	}
	ctx.Data["WorkspaceHistory"] = history
	ctx.Data["WorkspaceRows"], ctx.Data["ListPager"] = paginateList(ctx, "task_detail", "page", history)
	ctx.HTML(http.StatusOK, tplTaskDetail)
}

// TaskEdit renders the edit form.
func TaskEdit(ctx *context.Context) {
	detail := loadTaskDetail(ctx)
	if detail == nil {
		return
	}
	if !detail.CanMutate {
		ctx.Flash.Error("当前状态不允许编辑任务")
		ctx.Redirect(taskDetailPath(detail.Task.ID))
		return
	}
	if err := loadTaskFormOptions(ctx); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if ctx.Data["FormDescription"] == nil {
		ctx.Data["FormDescription"] = detail.Task.Description
	}
	if ctx.Data["FormWorkGoal"] == nil {
		ctx.Data["FormWorkGoal"] = detail.Task.WorkGoal
	}
	if ctx.Data["FormAcceptanceCriteria"] == nil {
		ctx.Data["FormAcceptanceCriteria"] = detail.Task.AcceptanceCriteria
	}
	if ctx.Data["FormStartedAt"] == nil {
		started := ""
		if !detail.Task.StartedAt.IsZero() {
			started = detail.Task.StartedAt.Format("2006-01-02T15:04")
		}
		ctx.Data["FormStartedAt"] = started
	}
	if ctx.Data["FormResultText"] == nil {
		ctx.Data["FormResultText"] = detail.Task.ResultText
	}
	if ctx.Data["FormTitle"] == nil {
		ctx.Data["FormTitle"] = detail.Task.TaskTitle
	}
	if ctx.Data["FormDueAt"] == nil {
		if detail.Task.DueAt.IsZero() {
			ctx.Data["FormDueAt"] = ""
		} else {
			ctx.Data["FormDueAt"] = detail.Task.DueAt.Format("2006-01-02")
		}
	}
	if ctx.Data["FormLeadID"] == nil {
		ctx.Data["FormLeadID"] = detail.Task.LeadID
	}
	if ctx.Data["FormProjectID"] == nil {
		ctx.Data["FormProjectID"] = detail.Task.ProjectID
	}
	if ctx.Data["FormProductID"] == nil {
		ctx.Data["FormProductID"] = detail.Task.ProductID
	}
	if ctx.Data["FormVersionID"] == nil {
		ctx.Data["FormVersionID"] = detail.Task.ProductVersionID
	}
	ctx.Data["Title"] = "编辑任务"
	ctx.Data["PageIsODMTasks"] = true
	ctx.Data["Task"] = detail.Task
	ctx.Data["TaskView"] = detail.View
	ctx.Data["Project"] = detail.Project
	ctx.Data["FormLockedProject"] = true
	ctx.Data["IsTaskEdit"] = true
	ctx.Data["TaskRequirement"] = detail.Requirement
	ctx.Data["TaskCategoryName"] = detail.CategoryName
	if detail.Requirement == nil {
		// Historical task: its requirement can be linked once confirmed.
		options, err := odm_service.ListTaskRequirementOptions(ctx, ctx.Doer, detail.Task.LeadID, detail.Task.ProjectID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["RequirementOptions"] = options
		if ctx.Data["FormRequirementID"] == nil {
			ctx.Data["FormRequirementID"] = int64(0)
		}
	}
	var posted url.Values
	if ctx.Req.Method == http.MethodPost {
		posted = ctx.Req.PostForm
	}
	fieldErrs, _ := ctx.Data["TaskExtFieldErrors"].(odm_service.FieldErrors)
	if section := odm_service.TaskExtFormForEdit(ctx, detail.Task, detail.CategoryName, posted, fieldErrs); section != nil {
		ctx.Data["TaskExtSections"] = []*odm_service.RequirementExtFormSection{section}
	}
	ctx.HTML(http.StatusOK, tplTaskEdit)
}

// TaskUpdate saves edited task fields.
func TaskUpdate(ctx *context.Context) {
	detail := loadTaskDetail(ctx)
	if detail == nil {
		return
	}
	if !detail.CanMutate {
		ctx.Flash.Error("当前状态不允许编辑任务")
		ctx.Redirect(taskDetailPath(detail.Task.ID))
		return
	}

	title := ctx.FormTrim("task_title")
	taskType := ctx.FormTrim("task_type")
	dueAt := ctx.FormTrim("due_at")
	leadID := ctx.FormInt64("lead_id")
	productID := ctx.FormInt64("product_id")
	versionID := ctx.FormInt64("product_version_id")

	input := odm_service.UpdateProjectTaskInput{
		TaskTitle:          title,
		Description:        ctx.FormTrim("description"),
		WorkGoal:           ctx.FormTrim("work_goal"),
		AcceptanceCriteria: ctx.FormTrim("acceptance_criteria"),
		ResultText:         ctx.FormTrim("result_text"),
		TaskType:           taskType,
		RequirementID:      ctx.FormInt64("requirement_id"),
		LeadID:             leadID,
		ProductID:          productID,
		ProductVersionID:   versionID,
	}
	if detail.Task.SchemaVersion > 0 {
		input.ExtForm = ctx.Req.PostForm
	}
	ctx.Data["FormRequirementID"] = input.RequirementID
	ctx.Data["FormStartedAt"] = ctx.FormTrim("started_at")
	started, startedErr := odm_service.ParseTaskStartedAt(ctx.FormTrim("started_at"))
	if startedErr != nil {
		ctx.Data["ErrorMsg"] = startedErr.Error()
		ctx.Data["FormTitle"], ctx.Data["FormType"] = title, taskType
		ctx.Data["FormDescription"], ctx.Data["FormWorkGoal"] = input.Description, input.WorkGoal
		ctx.Data["FormAcceptanceCriteria"], ctx.Data["FormResultText"] = input.AcceptanceCriteria, input.ResultText
		ctx.Data["FormDueAt"], ctx.Data["FormLeadID"], ctx.Data["FormProductID"], ctx.Data["FormVersionID"] = dueAt, leadID, productID, versionID
		TaskEdit(ctx)
		return
	}
	input.StartedAt = &started
	if dueAt == "" {
		input.ClearDueAt = true
	} else {
		parsed, err := odm_service.ParseDate(dueAt)
		if err != nil {
			ctx.Flash.Error("截止日期格式不正确")
			ctx.Data["FormTitle"] = title
			ctx.Data["FormDescription"] = input.Description
			ctx.Data["FormWorkGoal"] = input.WorkGoal
			ctx.Data["FormAcceptanceCriteria"] = input.AcceptanceCriteria
			ctx.Data["FormResultText"] = input.ResultText
			ctx.Data["FormType"] = taskType
			ctx.Data["FormDueAt"] = dueAt
			ctx.Data["FormLeadID"] = leadID
			ctx.Data["FormProjectID"] = detail.Task.ProjectID
			ctx.Data["FormProductID"] = productID
			ctx.Data["FormVersionID"] = versionID
			TaskEdit(ctx)
			return
		}
		input.DueAt = parsed
	}

	if err := odm_service.UpdateProjectTask(ctx, ctx.Doer, detail.Task.ID, input); err != nil {
		setTaskSaveError(ctx, err)
		ctx.Data["FormTitle"] = title
		ctx.Data["FormDescription"] = input.Description
		ctx.Data["FormWorkGoal"] = input.WorkGoal
		ctx.Data["FormAcceptanceCriteria"] = input.AcceptanceCriteria
		ctx.Data["FormResultText"] = input.ResultText
		ctx.Data["FormType"] = taskType
		ctx.Data["FormDueAt"] = dueAt
		ctx.Data["FormProjectID"] = detail.Task.ProjectID
		ctx.Data["FormProductID"] = productID
		ctx.Data["FormVersionID"] = versionID
		TaskEdit(ctx)
		return
	}

	ctx.Flash.Success("任务已更新")
	ctx.Redirect(taskDetailPath(detail.Task.ID))
}

// TaskAssignView renders the assign form.
func TaskAssignView(ctx *context.Context) {
	detail := loadTaskDetail(ctx)
	if detail == nil {
		return
	}
	if !detail.CanMutate {
		ctx.Flash.Error("当前状态不允许指派任务")
		ctx.Redirect(taskDetailPath(detail.Task.ID))
		return
	}
	assignTaskPageData(ctx, detail)
	ctx.Data["Title"] = "指派任务"
	if ctx.Data["DefaultAssignee"] == nil {
		if detail.Task.AssigneeID > 0 {
			if user, err := user_model.GetUserByID(ctx, detail.Task.AssigneeID); err == nil {
				ctx.Data["DefaultAssignee"] = user.Name
			}
		}
		if ctx.Data["DefaultAssignee"] == nil && ctx.Doer != nil {
			ctx.Data["DefaultAssignee"] = ctx.Doer.Name
		}
	}
	ctx.HTML(http.StatusOK, tplTaskAssign)
}

// TaskAssign changes the task assignee.
func TaskAssign(ctx *context.Context) {
	detail := loadTaskDetail(ctx)
	if detail == nil {
		return
	}
	if !detail.CanMutate {
		ctx.Flash.Error("当前状态不允许指派任务")
		ctx.Redirect(taskDetailPath(detail.Task.ID))
		return
	}

	// The detail page dialog posts the picked person id; the older assign
	// page posts a user name.
	assigneeID := formOwnerID(ctx)
	if assigneeID == 0 {
		if assigneeName := ctx.FormTrim("assignee_name"); assigneeName != "" {
			if user, err := user_model.GetIndividualUserByName(ctx, assigneeName); err == nil {
				assigneeID = user.ID
			} else if !user_model.IsErrUserNotExist(err) {
				ctx.Flash.Error(err.Error())
				ctx.Redirect(taskDetailPath(detail.Task.ID))
				return
			}
		}
	}
	assignee, err := odm_service.RequireActiveStaff(ctx, assigneeID, "处理人")
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(taskDetailPath(detail.Task.ID))
		return
	}
	if err := odm_service.AssignProjectTaskWithReason(ctx, ctx.Doer, detail.Task.ID, assignee.ID, odm_service.TaskAssignReasonManual); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(taskDetailPath(detail.Task.ID))
		return
	}
	ctx.Flash.Success("处理人已更新")
	ctx.Redirect(taskDetailPath(detail.Task.ID))
}

// TaskComplete marks the task completed.
func TaskComplete(ctx *context.Context) {
	detail := loadTaskDetail(ctx)
	if detail == nil {
		return
	}
	if !detail.CanComplete {
		ctx.Flash.Error("当前状态不允许完成任务（计划中的任务需先正式下达）")
		ctx.Redirect(taskDetailPath(detail.Task.ID))
		return
	}
	if err := odm_service.EnsureCanCompleteProjectTask(ctx, ctx.Doer, detail.Task, detail.Requirement); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(taskDetailPath(detail.Task.ID))
		return
	}
	// T07: tasks with completion fields save the result, backfill the
	// requirement and complete in one transaction; others use the existing
	// rules.
	form := requirementPostedForm(ctx)
	cfg, err := odm_service.ParseProcessTaskConfig(detail.Task.ProcessConfigJSON)
	if err == nil {
		action := odm_service.TaskExecutionAction(cfg)
		if action == odm_service.TaskActionRequirementFollowup && !hasPerm(ctx, "odm:requirement:followup-add") {
			renderPermNoAccess(ctx, "odm:requirement:followup-add")
			return
		}
		if action != "" {
			err = odm_service.CompleteTaskExecution(ctx, ctx.Doer, detail.Task.ID, form)
		} else {
			err = odm_service.CompleteProjectTaskWithFields(ctx, ctx.Doer, detail.Task.ID, form)
		}
	}
	if err != nil {
		var failure *odm_service.TaskCompletionError
		if odm_service.TaskExecutionAction(cfg) != "" || errors.As(err, &failure) {
			ctx.Data["TaskExecutionPosted"] = form
			if failure == nil {
				errors.As(err, &failure)
			}
			ctx.Data["ErrorMsg"] = err.Error()
			ctx.Data["TaskCompletionError"] = failure
			ctx.Data["TaskCompletionPosted"] = form
			ctx.Data["TaskCompletionFailed"] = true
			renderTaskDetail(ctx, detail)
			return
		}
		ctx.Flash.Error(err.Error())
		ctx.Redirect(taskDetailPath(detail.Task.ID))
		return
	}
	ctx.Flash.Success("任务已完成")
	ctx.Redirect(taskDetailPath(detail.Task.ID))
}

// TaskCancel cancels the task.
func TaskCancel(ctx *context.Context) {
	detail := loadTaskDetail(ctx)
	if detail == nil {
		return
	}
	if !detail.CanMutate {
		ctx.Flash.Error("当前状态不允许取消任务")
		ctx.Redirect(taskDetailPath(detail.Task.ID))
		return
	}
	if err := odm_service.ChangeProjectTaskStatus(ctx, ctx.Doer, detail.Task.ID, odm_model.ProjectTaskStatusCancelled); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(taskDetailPath(detail.Task.ID))
		return
	}
	ctx.Flash.Success("任务已取消")
	ctx.Redirect(taskDetailPath(detail.Task.ID))
}

// TaskRelease formally releases a planned task (计划中 → 待处理), after which
// it appears in the assignee's to-do list.
func TaskRelease(ctx *context.Context) {
	detail := loadTaskDetail(ctx)
	if detail == nil {
		return
	}
	target := taskDetailPath(detail.Task.ID)
	if ctx.FormTrim("from") == "requirement" && detail.Task.RequirementID > 0 {
		target = fmt.Sprintf("%s/odm/work-items/%d?tab=tasks#odm-requirement-tasks", setting.AppSubURL, detail.Task.RequirementID)
	}
	if err := odm_service.ReleaseProjectTask(ctx, ctx.Doer, detail.Task.ID); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(target)
		return
	}
	ctx.Flash.Success(fmt.Sprintf("任务「%s」已正式下达，已进入处理人的待办", detail.Task.TaskTitle))
	ctx.Redirect(target)
}

// TaskIssueCreate creates a Gitea Issue and links it to the task.
func TaskIssueCreate(ctx *context.Context) {
	detail := loadTaskDetail(ctx)
	if detail == nil {
		return
	}
	if !detail.CanCreateIssue {
		ctx.Flash.Error("当前任务不能创建工程工单")
		ctx.Redirect(taskDetailPath(detail.Task.ID) + "?tab=issues")
		return
	}

	title := ctx.FormTrim("issue_title")
	content := ctx.FormTrim("issue_content")
	assigneeName := ctx.FormTrim("issue_assignee_name")

	input := odm_service.CreateProjectTaskIssueInput{
		TaskID:  detail.Task.ID,
		Title:   title,
		Content: content,
	}
	if assigneeName != "" {
		assignee, err := user_model.GetIndividualUserByName(ctx, assigneeName)
		if err != nil {
			if user_model.IsErrUserNotExist(err) {
				ctx.Data["ErrorMsg"] = "工单处理人不存在，请从用户列表中选择"
			} else {
				ctx.Data["ErrorMsg"] = err.Error()
			}
			ctx.Data["IssueTitle"] = title
			ctx.Data["IssueContent"] = content
			ctx.Data["IssueAssignee"] = assigneeName
			assignTaskPageData(ctx, detail)
			ctx.Data["ActiveTab"] = "issues"
			ctx.HTML(http.StatusOK, tplTaskDetail)
			return
		}
		input.AssigneeID = assignee.ID
	}

	_, _, err := odm_service.CreateProjectTaskIssue(ctx, ctx.Doer, input)
	if err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		ctx.Data["IssueTitle"] = title
		ctx.Data["IssueContent"] = content
		ctx.Data["IssueAssignee"] = assigneeName
		assignTaskPageData(ctx, detail)
		ctx.Data["ActiveTab"] = "issues"
		ctx.HTML(http.StatusOK, tplTaskDetail)
		return
	}

	ctx.Flash.Success("工程工单已创建")
	ctx.Redirect(taskDetailPath(detail.Task.ID) + "?tab=issues")
}
