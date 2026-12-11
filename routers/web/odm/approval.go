// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplMyApprovalList     = "odm/approval_list"
	tplMyApprovalDetail   = "odm/approval_detail"
	tplAdminApprovalList  = "admin/odm/approval_list"
	tplAdminApprovalFlow  = "odm/approval_flow_list"
	tplAdminApprovalNew   = "odm/approval_flow_new"
	approvalFlowStepCount = 5
)

// approvalTaskView decorates one task with the display fields of the page.
type approvalTaskView struct {
	Task *odm_model.ApprovalTask
	// Mine marks a pending task of the current user.
	Mine bool
	// DecidedAtText is preformatted so the template never formats a pointer.
	DecidedAtText string
}

// myApprovalListRow is one row in the active tab. Only pending rows have a
// specific actionable task; the other tabs list whole approval instances.
type myApprovalListRow struct {
	Task       *odm_model.ApprovalTask
	Instance   *odm_model.ApprovalInstance
	ObjectName string
	URL        string
}

type myApprovalTab struct {
	Code  string
	Label string
	URL   string
}

// approvalInstanceView is the shared detail payload of both the approver page
// and the admin page.
type approvalInstanceView struct {
	Instance    *odm_model.ApprovalInstance
	BusinessURL string
	Steps       []odm_service.ApprovalStepSnapshot
	Tasks       []approvalTaskView
	Records     []*odm_model.ApprovalRecord
}

// loadApprovalInstanceDetail assembles the instance, its frozen steps, tasks
// and audit records. The action area is built by approvalShellActions.
func loadApprovalInstanceDetail(ctx *context.Context, instance *odm_model.ApprovalInstance, doerID int64) (*approvalInstanceView, error) {
	steps, err := odm_service.DecodeApprovalSnapshot(instance.ApproverSnapshot)
	if err != nil {
		return nil, err
	}
	tasks, err := odm_model.ListApprovalTasksByInstance(ctx, instance.ID)
	if err != nil {
		return nil, err
	}
	records, err := odm_model.ListApprovalRecordsByInstance(ctx, instance.ID)
	if err != nil {
		return nil, err
	}
	view := &approvalInstanceView{Instance: instance, Steps: steps, Records: records}
	// The project team of the submission is part of the frozen snapshot; the
	// page no longer reads today's team.
	for _, task := range tasks {
		mine := task.Status == odm_model.ApprovalTaskStatusPending && doerID > 0 && task.AssigneeID == doerID
		decidedAt := ""
		if task.DecidedAt != nil {
			decidedAt = task.DecidedAt.Format("2006-01-02 15:04")
		}
		view.Tasks = append(view.Tasks, approvalTaskView{Task: task, Mine: mine, DecidedAtText: decidedAt})
	}
	return view, nil
}

// attachRequirementApprovalHeritage adds the requirement summary used on the
// approval detail of a requirement, including the original requirement and
// skipped action items of a change. Other business types are left unchanged.
func attachRequirementApprovalHeritage(ctx *context.Context, view *approvalInstanceView, instance *odm_model.ApprovalInstance) bool {
	if instance == nil || instance.BusinessType != "requirement" || instance.BusinessID <= 0 {
		return true
	}
	item, err := odm_model.GetProjectRequirementByID(ctx, instance.BusinessID)
	if err != nil {
		if strings.Contains(err.Error(), "工作事项不存在") || strings.Contains(err.Error(), "工作事项ID无效") {
			return true
		}
		ctx.ServerErrorAuto(err)
		return false
	}
	heritage, err := odm_service.LoadRequirementHeritage(ctx, ctx.Doer, item)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	if view != nil {
		view.BusinessURL = heritage.DetailURL
	}
	ctx.Data["RequirementHeritage"] = heritage
	return true
}

/* ------------------------------------------------------------------ */
/* "我的审批"：普通审批人入口，不要求站点管理员身份。                  */
/* ------------------------------------------------------------------ */

const myApprovalListPath = "/-/approvals"

func normalizeMyApprovalTab(tab string) string {
	switch tab {
	case "submitted", "handled":
		return tab
	default:
		return "pending"
	}
}

// myApprovalListQuery carries only the personal list view, never an arbitrary
// return URL. Both a tab link and the detail page can reuse it.
func myApprovalListQuery(tab string, page, limit int) url.Values {
	query := url.Values{"tab": {normalizeMyApprovalTab(tab)}}
	if page > 1 {
		query.Set("page", strconv.Itoa(page))
	}
	if validListPageSize(limit) {
		query.Set("limit", strconv.Itoa(limit))
	}
	return query
}

func myApprovalListURL(tab string, page, limit int) string {
	return setting.AppSubURL + myApprovalListPath + "?" + myApprovalListQuery(tab, page, limit).Encode()
}

// MyApprovalList queries only the selected view. Each view keeps its existing
// access filter and uses the same page-size preference and pager.
func MyApprovalList(ctx *context.Context) {
	tab := normalizeMyApprovalTab(ctx.FormTrim("tab"))
	page, pageSize := listPageNum(ctx, "page"), resolveListPageSize(ctx, "my_approval")
	limit := ctx.FormInt("limit")

	rows := make([]myApprovalListRow, 0, pageSize)
	names := odm_service.ApprovalObjectNameMap()
	appendRow := func(instance *odm_model.ApprovalInstance, task *odm_model.ApprovalTask) {
		name := names[instance.BusinessType]
		if name == "" {
			name = instance.BusinessType
		}
		rows = append(rows, myApprovalListRow{Task: task, Instance: instance, ObjectName: name})
	}

	var total int64
	var pendingCount int64
	switch tab {
	case "submitted":
		items, count, err := odm_model.ListApprovalInstances(ctx, odm_model.ApprovalInstanceListOptions{
			InitiatedBy: ctx.Doer.ID,
			Page:        page,
			PageSize:    pageSize,
		})
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		total = count
		for _, item := range items {
			appendRow(item, nil)
		}
	case "handled":
		// Approved, returned, gave an add-sign opinion on, or transferred away.
		items, count, err := odm_model.ListApprovalInstancesHandledBy(ctx, ctx.Doer.ID, page, pageSize)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		total = count
		for _, item := range items {
			appendRow(item, nil)
		}
	default:
		tasks, count, err := odm_model.ListApprovalTasksForUserPage(ctx, ctx.Doer.ID, page, pageSize)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		total, pendingCount = count, count
		for _, task := range tasks {
			instance, err := odm_model.GetApprovalInstanceByID(ctx, task.InstanceID)
			if err != nil {
				continue
			}
			appendRow(instance, task)
		}
	}
	if tab != "pending" {
		pendingCount = odm_service.ApprovalPendingCount(ctx, ctx.Doer.ID)
	}

	pager := publishListPager(ctx, "my_approval", total, page, pageSize)
	if page > pager.TotalPages {
		ctx.Redirect(myApprovalListURL(tab, pager.TotalPages, limit))
		return
	}
	for i := range rows {
		query := myApprovalListQuery(tab, page, limit)
		if rows[i].Task != nil {
			query.Set("task", strconv.FormatInt(rows[i].Task.ID, 10))
		}
		rows[i].URL = fmt.Sprintf("%s%s/%d?%s", setting.AppSubURL, myApprovalListPath, rows[i].Instance.ID, query.Encode())
	}

	ctx.Data["Title"] = "我的审批"
	ctx.Data["PageIsODMApprovals"] = true
	ctx.Data["ApprovalTab"] = tab
	ctx.Data["ApprovalTabs"] = []myApprovalTab{
		{Code: "pending", Label: "待我审批", URL: myApprovalListURL("pending", 1, limit)},
		{Code: "submitted", Label: "我发起的", URL: myApprovalListURL("submitted", 1, limit)},
		{Code: "handled", Label: "我已办理", URL: myApprovalListURL("handled", 1, limit)},
	}
	ctx.Data["ApprovalRows"] = rows
	ctx.Data["PendingCount"] = pendingCount
	ctx.HTML(http.StatusOK, tplMyApprovalList)
}

// MyApprovalDetail renders one instance for its initiator or one of its
// participants. Any other user gets a 404 so the page does not leak titles.
// The action area acts on the current user's open task of the current step,
// or on ?task=<id> when it names one of the user's own tasks.
func MyApprovalDetail(ctx *context.Context) {
	instance, err := odm_service.GetApprovalInstanceForUser(ctx, ctx.Doer, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	view, err := loadApprovalInstanceDetail(ctx, instance, ctx.Doer.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if !attachRequirementApprovalHeritage(ctx, view, instance) {
		return
	}

	tasks := make([]*odm_model.ApprovalTask, 0, len(view.Tasks))
	for _, row := range view.Tasks {
		tasks = append(tasks, row.Task)
	}
	var task *odm_model.ApprovalTask
	if wanted := ctx.FormInt64("task"); wanted > 0 {
		for _, item := range tasks {
			if item.ID == wanted && item.AssigneeID == ctx.Doer.ID {
				task = item
				break
			}
		}
	}
	if task == nil {
		task = odm_service.ApprovalCurrentTaskOf(instance, tasks, ctx.Doer.ID)
	}
	shell := buildApprovalShell(ctx, view, false)
	if tab := ctx.FormTrim("tab"); tab != "" {
		shell.BackURL = myApprovalListURL(tab, listPageNum(ctx, "page"), ctx.FormInt("limit"))
	}
	fillApprovalShellDocument(shell, instance)
	fillApprovalShellActions(shell, instance, task, ctx.Doer.ID)
	actions := &shell.Actions
	if instance.InitiatedBy == ctx.Doer.ID {
		actions.CanResubmit = instance.Status == odm_model.ApprovalInstanceStatusReturned || instance.Status == odm_model.ApprovalInstanceStatusCancelled
		actions.Withdrawn = instance.Status == odm_model.ApprovalInstanceStatusCancelled
		actions.ResubmitURL = fmt.Sprintf("%s/-/approvals/%d/resubmit", setting.AppSubURL, instance.ID)
		actions.CanWithdraw = instance.Status == odm_model.ApprovalInstanceStatusPending
		actions.WithdrawURL = fmt.Sprintf("%s/-/approvals/%d/withdraw", setting.AppSubURL, instance.ID)
		if instance.FlowKind == odm_model.ApprovalFlowKindLeadReview {
			// T34: a lead review is resubmitted from its lead draft.
			actions.WithdrawLabel = "撤回本轮评审"
			if actions.CanResubmit {
				actions.CanResubmit = false
				if draft, err := odm_model.GetLeadDraftByLeadID(ctx, instance.BusinessID); err == nil && draft != nil && draft.CreatedBy == ctx.Doer.ID {
					actions.ResubmitLink = leadDraftPath(draft.ID, odm_service.LeadDraftStepBasics)
				}
			}
		}
		actions.Any = actions.Any || actions.CanResubmit || actions.CanWithdraw
		actions.Any = actions.Any || actions.ResubmitLink != ""
	}

	ctx.Data["Title"] = "审批详情"
	ctx.Data["PageIsODMApprovals"] = true
	ctx.Data["Instance"] = instance
	ctx.Data["Detail"] = view
	ctx.Data["AdminView"] = false
	ctx.Data["ObjectName"] = approvalObjectName(instance.BusinessType)
	ctx.Data["ApprovalShell"] = shell
	ctx.HTML(http.StatusOK, tplMyApprovalDetail)
}

// MyApprovalDecide runs one action of the current user on one task: approve,
// return, transfer or add-sign. Any other action value is refused; nothing
// defaults to approve.
func MyApprovalDecide(ctx *context.Context) {
	taskID := ctx.PathParamInt64("id")
	action := ctx.FormTrim("action")
	input := odm_service.ApprovalActionInput{
		TaskID:       taskID,
		Action:       action,
		Comment:      ctx.FormTrim("comment"),
		TargetUserID: ctx.FormInt64("target_user_id"),
		RequestID:    ctx.FormTrim("request_id"),
		Actor:        ctx.Doer,
		TraceID:      ctx.FormString("trace_id"),
	}
	if raw := ctx.FormTrim("assignment_version"); raw != "" {
		version, err := strconv.Atoi(raw)
		if err != nil {
			ctx.Flash.Error("审批任务版本不正确，请刷新页面后再操作")
			ctx.Redirect(approvalTaskReturnURL(ctx, taskID))
			return
		}
		input.ExpectedVersion, input.HasExpectedVersion = version, true
	}
	result, err := odm_service.ExecuteApprovalAction(ctx, input)
	switch {
	case err != nil:
		ctx.Flash.Error(err.Error())
		ctx.Redirect(approvalTaskReturnURL(ctx, taskID))
		return
	case result.Duplicate:
		ctx.Flash.Info("该操作已经提交过，无需重复提交")
	case action == odm_service.ApprovalUserActionApprove:
		ctx.Flash.Success("已同意")
	case action == odm_service.ApprovalUserActionReturn:
		ctx.Flash.Info("已退回，发起人可修改后重新提交")
	case action == odm_service.ApprovalUserActionTransfer:
		ctx.Flash.Success("已转办，任务已交给 " + result.TargetUser.DisplayName())
	case action == odm_service.ApprovalUserActionAddSign:
		ctx.Flash.Success("已发起加签，等待 " + result.TargetUser.DisplayName() + " 给出意见")
	}
	ctx.Redirect(setting.AppSubURL + "/-/approvals")
}

// approvalTaskReturnURL sends a failed action back to the detail page of the
// task's instance, so the user sees the message next to the document.
func approvalTaskReturnURL(ctx *context.Context, taskID int64) string {
	if task, err := odm_model.GetApprovalTaskByID(ctx, taskID); err == nil {
		return fmt.Sprintf("%s/-/approvals/%d", setting.AppSubURL, task.InstanceID)
	}
	return setting.AppSubURL + "/-/approvals"
}

// MyApprovalResubmit re-enters a returned submission with the same business
// record, linking the new instance to the returned one.
func MyApprovalResubmit(ctx *context.Context) {
	instance, err := odm_service.GetApprovalInstanceForUser(ctx, ctx.Doer, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return
	}

	result, err := odm_service.SubmitExistingBusinessForApproval(
		ctx, ctx.Doer, instance.BusinessType, instance.BusinessID, instance.BusinessTitle,
		odm_service.NewApprovalTraceID(), ctx.FormString("submit_token"), instance.ID,
	)
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		reportApprovalResult(ctx, "已重新提交审批", result)
	}
	ctx.Redirect(setting.AppSubURL + "/-/approvals")
}

/* ------------------------------------------------------------------ */
/* 管理后台：审批流程配置与实例查询。                                   */
/* ------------------------------------------------------------------ */

// AdminApprovalInstanceList lists every instance for site administrators.

// MyApprovalWithdraw lets the initiator cancel a running approval.
func MyApprovalWithdraw(ctx *context.Context) {
	instance, err := odm_service.GetApprovalInstanceForUser(ctx, ctx.Doer, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	_, err = odm_service.WithdrawApproval(ctx, ctx.Doer, instance.ID, ctx.FormTrim("comment"))
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("已撤回审批，可修改后重新提交")
	}
	ctx.Redirect(setting.AppSubURL + "/-/approvals")
}

func AdminApprovalInstanceList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	opts := odm_model.ApprovalInstanceListOptions{
		Keyword:      ctx.FormTrim("q"),
		BusinessType: ctx.FormTrim("business_type"),
		Status:       ctx.FormTrim("status"),
		Page:         page,
		PageSize:     20,
	}
	items, total, err := odm_model.ListApprovalInstances(ctx, opts)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "审批管理"
	ctx.Data["PageIsAdminODMApprovals"] = true
	ctx.Data["Instances"] = items
	ctx.Data["Total"] = total
	ctx.Data["Keyword"] = opts.Keyword
	ctx.Data["BusinessType"] = opts.BusinessType
	ctx.Data["Status"] = opts.Status
	ctx.Data["ObjectNames"] = odm_service.ApprovalObjectNameMap()
	ctx.Data["BusinessObjects"] = odm_service.ListApprovalBusinessObjectDefinitions()
	ctx.Data["Page"] = page
	pageURL := func(target int) string {
		values := url.Values{}
		values.Set("page", strconv.Itoa(target))
		if opts.Keyword != "" {
			values.Set("q", opts.Keyword)
		}
		if opts.BusinessType != "" {
			values.Set("business_type", opts.BusinessType)
		}
		if opts.Status != "" {
			values.Set("status", opts.Status)
		}
		return setting.AppSubURL + "/-/admin/odm/approvals?" + values.Encode()
	}
	if page > 1 {
		ctx.Data["PrevURL"] = pageURL(page - 1)
	}
	if int64(page*20) < total {
		ctx.Data["NextURL"] = pageURL(page + 1)
	}
	ctx.HTML(http.StatusOK, tplAdminApprovalList)
}

// AdminApprovalDetail renders one instance with the administrator actions
// (approve / return only, no reassignment).
func AdminApprovalDetail(ctx *context.Context) {
	instance, err := odm_model.GetApprovalInstanceByID(ctx, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	view, err := loadApprovalInstanceDetail(ctx, instance, 0)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if !attachRequirementApprovalHeritage(ctx, view, instance) {
		return
	}
	shell := buildApprovalShell(ctx, view, true)
	fillApprovalShellDocument(shell, instance)
	if instance.Status == odm_model.ApprovalInstanceStatusPending {
		// The administrator override decides the whole current step; it never
		// transfers or adds a signer.
		shell.Actions = approvalShellActions{
			Any: true, Admin: true, Approve: true, Return: true,
			CurrentNode:    fmt.Sprintf("第 %d 级", instance.CurrentStep),
			FormAction:     fmt.Sprintf("%s/-/admin/odm/approvals/%d/decide", setting.AppSubURL, instance.ID),
			TraceID:        odm_service.NewApprovalTraceID(),
			ApproveLabel:   "管理员通过",
			ReturnLabel:    "管理员退回",
			ApproveConfirm: "确认以管理员身份通过当前节点？当前节点的全部待办（含加签）会关闭。",
			ReturnConfirm:  "确认以管理员身份退回？本轮审批立即结束。",
			Notice:         "管理员通过会关闭当前节点的全部待办并进入下一节点；若已是最后节点，则整单审批通过。管理员退回会立即结束本轮审批。操作均留痕。",
		}
		if instance.FlowKind != "" {
			// T34: a lead review cannot be approved by an administrator.
			shell.Actions.Approve, shell.Actions.ApproveLabel = false, ""
			shell.Actions.Notice = "线索评审只能由团队确认和机会点负责人审批，管理员不能直接通过；管理员退回会立即结束本轮评审并释放生成的首批工作事项。操作均留痕。"
		}
	}

	ctx.Data["Title"] = "审批详情"
	ctx.Data["PageIsAdminODMApprovals"] = true
	ctx.Data["Instance"] = instance
	ctx.Data["Detail"] = view
	ctx.Data["AdminView"] = true
	ctx.Data["ObjectName"] = approvalObjectName(instance.BusinessType)
	ctx.Data["ApprovalShell"] = shell
	ctx.HTML(http.StatusOK, tplMyApprovalDetail)
}

// AdminApprovalDecide applies the administrator override. It is logged as an
// admin action in the instance records, never as a normal approver decision.
func AdminApprovalDecide(ctx *context.Context) {
	instanceID := ctx.PathParamInt64("id")
	comment := ctx.FormTrim("comment")
	traceID := ctx.FormString("trace_id")

	var err error
	switch ctx.FormTrim("action") {
	case odm_service.ApprovalUserActionReturn:
		_, err = odm_service.AdminReturnApproval(ctx, ctx.Doer, instanceID, comment, traceID)
	case odm_service.ApprovalUserActionApprove:
		_, err = odm_service.AdminApproveApproval(ctx, ctx.Doer, instanceID, comment, traceID)
	default:
		err = odm_service.ErrApprovalUnknownAction
	}
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(fmt.Sprintf("%s/-/admin/odm/approvals/%d", setting.AppSubURL, instanceID))
		return
	}
	ctx.Flash.Success("管理员操作已完成")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/approvals")
}

// AdminApprovalFlowList lists the configured flow versions.
func AdminApprovalFlowList(ctx *context.Context) {
	page := listPageNum(ctx, "page")
	pageSize := resolveListPageSize(ctx, "approval_flow")
	items, total, err := odm_model.ListApprovalDefinitions(ctx, odm_model.ApprovalDefinitionListOptions{Page: page, PageSize: pageSize})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	publishListPager(ctx, "approval_flow", total, page, pageSize)
	names := odm_service.ApprovalObjectNameMap()
	views := make([]*odm_service.ApprovalDefinitionView, 0, len(items))
	for _, item := range items {
		views = append(views, odm_service.BuildApprovalDefinitionView(item, names[item.BusinessObjectCode]))
	}

	ctx.Data["Title"] = "审批流程"
	ctx.Data["PageIsODMApprovalFlows"] = true
	ctx.Data["Flows"] = views
	ctx.Data["Total"] = total
	ctx.Data["BusinessObjects"] = odm_service.ListApprovalBusinessObjectDefinitions()
	ctx.HTML(http.StatusOK, tplAdminApprovalFlow)
}

// AdminApprovalFlowNew renders the flow form.
func AdminApprovalFlowNew(ctx *context.Context) {
	roles, _, err := odm_service.ListRoles(ctx, odm_model.RoleListOptions{Page: 1, PageSize: 200})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "新增审批流程"
	ctx.Data["PageIsODMApprovalFlows"] = true
	ctx.Data["BusinessObjects"] = odm_service.ListApprovalBusinessObjectDefinitions()
	ctx.Data["Roles"] = roles
	ctx.Data["StepSlots"] = approvalFlowStepSlots()
	ctx.Data["Form"] = map[string]string{}
	ctx.HTML(http.StatusOK, tplAdminApprovalNew)
}

// AdminApprovalFlowCreate turns the submitted step slots into one flow version.
// Empty slots are ignored; a slot without an approver is a field error.
func AdminApprovalFlowCreate(ctx *context.Context) {
	input, spec, err := readApprovalFlowForm(ctx)
	if err != nil {
		renderApprovalFlowError(ctx, err)
		return
	}

	if _, err := odm_service.SaveApprovalDefinition(ctx, ctx.Doer, odm_service.ApprovalDefinitionInput{
		BusinessObjectCode: input["business_object_code"],
		Name:               input["name"],
		Description:        input["description"],
		Spec:               spec,
	}); err != nil {
		renderApprovalFlowError(ctx, err)
		return
	}
	ctx.Flash.Success("审批流程已保存并启用")
	ctx.Redirect(setting.AppSubURL + "/odm/approval-flows")
}

// AdminApprovalFlowStatus enables or disables one flow version.
func AdminApprovalFlowStatus(ctx *context.Context) {
	enabled := ctx.FormString("enabled") == "true"
	if err := odm_service.SetApprovalDefinitionStatus(ctx, ctx.Doer, ctx.PathParamInt64("id"), enabled); err != nil {
		ctx.Flash.Error(err.Error())
	} else if enabled {
		ctx.Flash.Success("审批流程已启用")
	} else {
		ctx.Flash.Success("审批流程已停用")
	}
	ctx.Redirect(setting.AppSubURL + "/odm/approval-flows")
}

// approvalFlowStepSlots numbers the fixed form slots so the template stays
// declarative.
func approvalFlowStepSlots() []int {
	slots := make([]int, 0, approvalFlowStepCount)
	for i := 1; i <= approvalFlowStepCount; i++ {
		slots = append(slots, i)
	}
	return slots
}

// renderApprovalFlowError re-renders the flow form with the submitted values so
// the administrator does not retype the whole flow.
func renderApprovalFlowError(ctx *context.Context, err error) {
	roles, _, roleErr := odm_service.ListRoles(ctx, odm_model.RoleListOptions{Page: 1, PageSize: 200})
	if roleErr != nil {
		ctx.ServerErrorAuto(roleErr)
		return
	}
	form := map[string]string{}
	for i := 1; i <= approvalFlowStepCount; i++ {
		suffix := strconv.Itoa(i)
		form["step_name_"+suffix] = ctx.FormTrim("step_name_" + suffix)
		form["approver_type_"+suffix] = ctx.FormTrim("approver_type_" + suffix)
		form["approver_users_"+suffix] = ctx.FormTrim("approver_users_" + suffix)
		form["approver_role_"+suffix] = ctx.FormTrim("approver_role_" + suffix)
	}
	form["business_object_code"] = ctx.FormTrim("business_object_code")
	form["name"] = ctx.FormTrim("name")
	form["description"] = ctx.FormTrim("description")

	ctx.Data["Title"] = "新增审批流程"
	ctx.Data["PageIsODMApprovalFlows"] = true
	ctx.Data["BusinessObjects"] = odm_service.ListApprovalBusinessObjectDefinitions()
	ctx.Data["Roles"] = roles
	ctx.Data["StepSlots"] = approvalFlowStepSlots()
	ctx.Data["Form"] = form
	ctx.Data["ErrorMsg"] = err.Error()
	ctx.HTML(http.StatusOK, tplAdminApprovalNew)
}

// readApprovalFlowForm parses the fixed step slots into a flow spec. Approver
// user names are resolved here, so an unknown name is reported as a field
// error instead of being dropped.
func readApprovalFlowForm(ctx *context.Context) (map[string]string, *odm_service.ApprovalFlowSpec, error) {
	form := map[string]string{
		"business_object_code": ctx.FormTrim("business_object_code"),
		"name":                 ctx.FormTrim("name"),
		"description":          ctx.FormTrim("description"),
	}
	spec := &odm_service.ApprovalFlowSpec{}
	for i := 1; i <= approvalFlowStepCount; i++ {
		suffix := strconv.Itoa(i)
		approverType := ctx.FormTrim("approver_type_" + suffix)
		stepName := ctx.FormTrim("step_name_" + suffix)
		userNames := ctx.FormTrim("approver_users_" + suffix)
		roleCode := ctx.FormTrim("approver_role_" + suffix)
		if approverType == "" && stepName == "" && userNames == "" && roleCode == "" {
			continue
		}
		if approverType == "" {
			return form, nil, fmt.Errorf("第 %d 个节点缺少审批人类型", i)
		}
		step := odm_service.ApprovalStepSpec{
			Name:     stepName,
			Approver: odm_service.ApprovalApproverSpec{Type: approverType, RoleCode: roleCode},
		}
		if userNames != "" {
			ids, err := resolveApproverUserNames(ctx, userNames)
			if err != nil {
				return form, nil, fmt.Errorf("第 %d 个节点: %w", i, err)
			}
			step.Approver.UserIDs = ids
		}
		spec.Steps = append(spec.Steps, step)
	}
	if len(spec.Steps) == 0 {
		return form, nil, errors.New("至少需要配置一个审批节点")
	}
	return form, spec, nil
}

// resolveApproverUserNames maps a comma separated login list to user IDs.
func resolveApproverUserNames(ctx *context.Context, raw string) ([]int64, error) {
	ids := make([]int64, 0, 4)
	for _, name := range strings.Split(raw, ",") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		target, err := user_model.GetUserByName(ctx, name)
		if err != nil {
			return nil, fmt.Errorf("审批人 %s 不存在", name)
		}
		ids = append(ids, target.ID)
	}
	if len(ids) == 0 {
		return nil, errors.New("审批人不能为空")
	}
	return ids, nil
}

func approvalObjectName(code string) string {
	names := odm_service.ApprovalObjectNameMap()
	if name, ok := names[code]; ok {
		return name
	}
	return code
}
