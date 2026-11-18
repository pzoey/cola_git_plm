// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"

	"github.com/google/uuid"
)

type portalMessageRow struct {
	*odm_model.ProjectMessage
	DirectionLabel, SyncLabel, AckLabel string
	AttachmentCount                     int
}
type portalPanel struct {
	ProjectID, TaskID, Total                       int64
	Rows                                           []*portalMessageRow
	HasNext                                        bool
	NextPage, PreviousPage                         int
	RequirementID, Category, Direction, State, URL string
	Categories                                     []*odm_model.ProjectMessageCategory
	Mappings                                       []*odm_model.ProjectExternalRequirement
}

func portalSyncLabel(state string) string {
	labels := map[string]string{"draft": "草稿，客户不可见", "pending": "等待发送", "received": "已接收，待处理", "processing": "同步处理中", "retry_wait": "等待重试", "pending_mapping": "待关联项目", "pending_reference": "等待原消息", "awaiting_remote": "对端处理中", "processed": "接收处理完成", "delivered": "Website 已接收", "failed": "同步失败"}
	if label, ok := labels[state]; ok {
		return label
	}
	return state
}
func portalAckLabel(state string) string {
	switch state {
	case "pending":
		return "等待客户确认"
	case "confirmed":
		return "客户已确认"
	case "changes_requested":
		return "客户提出修改"
	default:
		return "无需确认"
	}
}
func portalUIError(ctx *context.Context, err error) {
	status, payload := odm_service.PortalErrorStatus(err)
	ctx.HTTPError(status, payload.Message)
}
func messageURL(id string) string { return setting.AppSubURL + "/odm/messages/" + id }
func loadPortalPanel(ctx *context.Context, projectID, taskID int64) error {
	f := odm_service.MessageFilter{ProjectID: projectID, TaskID: taskID, RequirementID: ctx.FormTrim("message_requirement"), Category: ctx.FormTrim("message_category"), Direction: ctx.FormTrim("message_direction"), State: ctx.FormTrim("message_state"), Page: max(1, ctx.FormInt("message_page"))}
	messages, total, err := odm_service.ListProjectMessages(ctx, ctx.Doer, f)
	if err != nil {
		return err
	}
	panel := &portalPanel{ProjectID: projectID, TaskID: taskID, Total: total, Rows: make([]*portalMessageRow, 0), HasNext: int64(f.Page*20) < total, NextPage: f.Page + 1, PreviousPage: f.Page - 1, RequirementID: f.RequirementID, Category: f.Category, Direction: f.Direction, State: f.State, URL: fmt.Sprintf("%s/odm/projects/%d/messages", setting.AppSubURL, projectID)}
	if taskID > 0 {
		panel.URL = fmt.Sprintf("%s/odm/tasks/%d?tab=messages", setting.AppSubURL, taskID)
	}
	for _, m := range messages {
		atts, err := odm_service.MessageAttachments(ctx, m.MessageID)
		if err != nil {
			return err
		}
		direction := "客户来信"
		if m.Direction == "outbound" {
			direction = "发给客户"
		}
		panel.Rows = append(panel.Rows, &portalMessageRow{ProjectMessage: m, DirectionLabel: direction, SyncLabel: portalSyncLabel(m.SyncState), AckLabel: portalAckLabel(m.AckState), AttachmentCount: len(atts)})
	}
	panel.Categories, err = odm_service.PortalCategories(ctx, true)
	if err != nil {
		return err
	}
	panel.Mappings, err = odm_service.ProjectPortalMappings(ctx, ctx.Doer, projectID)
	if err != nil {
		return err
	}
	ctx.Data["PortalPanel"] = panel
	return nil
}
func ProjectMessages(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if err := loadPortalPanel(ctx, id, ctx.FormInt64("task_id")); err != nil {
		portalUIError(ctx, err)
		return
	}
	project, err := odm_model.GetProjectByID(ctx, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	ctx.Data["Project"] = project
	ctx.Data["Title"] = "客户往来消息"
	ctx.HTML(200, "odm/message_list")
}
func MessageNew(ctx *context.Context) {
	taskID := ctx.FormInt64("task_id")
	projectID := ctx.FormInt64("project_id")
	replyID := ctx.FormTrim("reply_to_message_id")
	if replyID != "" {
		ref, err := odm_service.GetProjectMessage(ctx, ctx.Doer, replyID)
		if err != nil {
			portalUIError(ctx, err)
			return
		}
		projectID = ref.ProjectID
		taskID = ref.SourceTaskID
		if taskID == 0 {
			ctx.Flash.Error("请先将客户来信关联到来源任务")
			ctx.Redirect(messageURL(replyID))
			return
		}
		ctx.Data["ReplyMessage"] = ref
	}
	if taskID > 0 {
		task, err := odm_service.GetProjectTaskByID(ctx, taskID)
		if err != nil {
			portalUIError(ctx, err)
			return
		}
		projectID = task.ProjectID
		ctx.Data["SourceTask"] = task
	}
	ok, err := odm_service.CanAccessProjectMessages(ctx, ctx.Doer, projectID)
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	if !ok {
		ctx.NotFound()
		return
	}
	tasks, _, err := odm_service.ListProjectTasksByProjectID(ctx, projectID, 1000)
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	bindings, err := odm_service.ProjectPortalMappings(ctx, ctx.Doer, projectID)
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	categories, err := odm_service.PortalCategories(ctx, true)
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Data["Title"] = "新建对外消息"
	ctx.Data["SourceTasks"] = tasks
	ctx.Data["PortalMappings"] = bindings
	ctx.Data["MessageCategories"] = categories
	ctx.Data["DraftID"] = uuid.NewString()
	ctx.Data["ProjectID"] = projectID
	ctx.HTML(200, "odm/message_new")
}
func messageInput(ctx *context.Context) odm_service.ProjectMessageInput {
	return odm_service.ProjectMessageInput{MessageID: ctx.FormTrim("message_id"), TaskID: ctx.FormInt64("task_id"), Revision: ctx.FormInt64("revision"), RequirementID: ctx.FormTrim("requirement_id"), CategoryCode: ctx.FormTrim("category_code"), Subject: ctx.FormTrim("subject"), Body: ctx.FormString("body"), ReplyToMessageID: ctx.FormTrim("reply_to_message_id")}
}
func MessageCreate(ctx *context.Context) {
	m, err := odm_service.CreateProjectMessageDraft(ctx, ctx.Doer, messageInput(ctx))
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Redirect(messageURL(m.MessageID))
}
func MessageDetail(ctx *context.Context) {
	id := ctx.PathParam("message_id")
	m, err := odm_service.GetProjectMessage(ctx, ctx.Doer, id)
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	atts, err := odm_service.MessageAttachments(ctx, id)
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	exchanges, err := odm_service.PortalMessageExchanges(ctx, id)
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	acks, err := odm_service.PortalMessageAcks(ctx, id)
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	audits, err := odm_service.PortalMessageAudits(ctx, id)
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	thread, err := odm_service.MessageThread(ctx, ctx.Doer, m, max(1, ctx.FormInt("thread_page")))
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	if m.ProjectID > 0 {
		bindings, err := odm_service.ProjectPortalMappings(ctx, ctx.Doer, m.ProjectID)
		if err != nil {
			portalUIError(ctx, err)
			return
		}
		ctx.Data["PortalMappings"] = bindings
		tasks, _, err := odm_service.ListProjectTasksByProjectID(ctx, m.ProjectID, 1000)
		if err != nil {
			portalUIError(ctx, err)
			return
		}
		ctx.Data["SourceTasks"] = tasks
	}
	cats, err := odm_service.PortalCategories(ctx, true)
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	if m.PublishState == "draft" {
		options, err := odm_service.ProjectMessageReferenceOptions(ctx, ctx.Doer, m)
		if err != nil {
			portalUIError(ctx, err)
			return
		}
		ctx.Data["MessageReferenceOptions"] = options
	}
	ctx.Data["Title"] = m.Subject
	ctx.Data["Message"] = m
	ctx.Data["MessageCategories"] = cats
	ctx.Data["MessageAttachments"] = atts
	ctx.Data["MessageExchanges"] = exchanges
	ctx.Data["MessageAcks"] = acks
	ctx.Data["MessageAudits"] = audits
	ctx.Data["MessageThread"] = thread
	ctx.Data["ThreadNextPage"] = max(1, ctx.FormInt("thread_page")) + 1
	ctx.Data["ThreadPreviousPage"] = max(1, ctx.FormInt("thread_page")) - 1
	ctx.Data["HasMoreThread"] = len(thread) == 20
	ctx.Data["MessageSyncLabel"] = portalSyncLabel(m.SyncState)
	ctx.Data["MessageAckLabel"] = portalAckLabel(m.AckState)
	ctx.Data["PortalSenderEmail"] = setting.ODMPortal.SenderEmail
	ctx.Data["PortalMaxFileMB"] = setting.ODMPortal.MaxFileSize >> 20
	ctx.Data["PortalMaxFiles"] = setting.ODMPortal.MaxFiles
	ctx.HTML(200, "odm/message_detail")
}
func MessageSave(ctx *context.Context) {
	in := messageInput(ctx)
	in.MessageID = ctx.PathParam("message_id")
	if err := odm_service.SaveProjectMessageDraft(ctx, ctx.Doer, in); err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Flash.Success("草稿已保存，请核对下方对外预览")
	ctx.Redirect(messageURL(in.MessageID))
}
func MessagePublish(ctx *context.Context) {
	id := ctx.PathParam("message_id")
	if err := odm_service.PublishProjectMessage(ctx, ctx.Doer, id, ctx.FormInt64("revision")); err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Flash.Success("消息已发布，等待同步到客户门户")
	ctx.Redirect(messageURL(id))
}
func MessageRetry(ctx *context.Context) {
	id := ctx.PathParam("message_id")
	if err := odm_service.RetryProjectMessage(ctx, ctx.Doer, id); err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Flash.Success("已安排重试原事件")
	ctx.Redirect(messageURL(id))
}
func MessageLinkTask(ctx *context.Context) {
	id := ctx.PathParam("message_id")
	if err := odm_service.LinkMessageTask(ctx, ctx.Doer, id, ctx.FormInt64("task_id")); err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Redirect(messageURL(id))
}
func MessageUpload(ctx *context.Context) {
	id := ctx.PathParam("message_id")
	// Authorize before parsing any multipart bytes.
	if _, err := odm_service.GetProjectMessage(ctx, ctx.Doer, id); err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Req.Body = http.MaxBytesReader(ctx.Resp, ctx.Req.Body, setting.ODMPortal.MaxFileSize+(1<<20))
	file, header, err := ctx.Req.FormFile("file")
	if ctx.Req.MultipartForm != nil {
		defer ctx.Req.MultipartForm.RemoveAll()
	}
	if err != nil {
		ctx.HTTPError(400, "请选择一个大小合法的附件")
		return
	}
	defer file.Close()
	if err = odm_service.UploadProjectMessageAttachment(ctx, ctx.Doer, id, header.Filename, file); err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Redirect(messageURL(id))
}
func MessageReference(ctx *context.Context) {
	id := ctx.PathParam("message_id")
	kind, reference, ok := strings.Cut(ctx.FormTrim("reference_choice"), ":")
	if !ok {
		kind = ctx.FormTrim("reference_kind")
		reference = ctx.FormTrim("reference")
	}
	if err := odm_service.ReferenceProjectMessageAttachment(ctx, ctx.Doer, id, kind, reference); err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Redirect(messageURL(id))
}

func MessageAttachmentDelete(ctx *context.Context) {
	id := ctx.PathParam("message_id")
	if err := odm_service.DeleteProjectMessageAttachment(ctx, ctx.Doer, id, ctx.PathParam("attachment_id")); err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Redirect(messageURL(id))
}
func MessageAttachmentDownload(ctx *context.Context) {
	a, err := odm_service.GetUserMessageAttachment(ctx, ctx.Doer, ctx.PathParam("message_id"), ctx.PathParam("attachment_id"))
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	if err = odm_service.ServeProjectMessageAttachment(ctx.Resp, ctx.Req, a); err != nil {
		portalUIError(ctx, err)
	}
}
func MessageCategories(ctx *context.Context) {
	categories, err := odm_service.PortalCategories(ctx, false)
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Data["MessageCategories"] = categories
	ctx.Data["Title"] = "项目消息类别"
	ctx.Data["PageIsAdminPortalCategories"] = true
	ctx.HTML(200, "admin/odm/message_categories")
}
func MessageCategorySave(ctx *context.Context) {
	c := &odm_model.ProjectMessageCategory{ID: ctx.FormInt64("id"), Code: ctx.FormTrim("code"), Name: ctx.FormTrim("name"), Description: ctx.FormTrim("description"), SortOrder: ctx.FormInt("sort_order"), Enabled: ctx.FormString("enabled") == "on", RequiresAck: ctx.FormString("requires_ack") == "on"}
	if err := odm_service.SavePortalCategory(ctx, ctx.Doer, c); err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/message-categories")
}
func PortalPendingMappings(ctx *context.Context) {
	page := max(1, ctx.FormInt("page"))
	rows, err := odm_service.ListPendingPortalMappings(ctx, ctx.Doer, page)
	if err != nil {
		portalUIError(ctx, err)
		return
	}
	// Show initial message subjects, not the raw transport payload or secret headers.
	type pendingRow struct {
		*odm_model.ProjectExternalRequirement
		Messages []*odm_model.ProjectMessage
	}
	items := make([]pendingRow, 0)
	for _, row := range rows {
		messages := make([]*odm_model.ProjectMessage, 0)
		if err = db.GetEngine(ctx).Where("external_requirement_id = ? AND direction = ?", row.RequirementID, "inbound").Asc("id").Limit(10).Find(&messages); err != nil {
			portalUIError(ctx, err)
			return
		}
		items = append(items, pendingRow{row, messages})
	}
	ctx.Data["PendingMappings"] = items
	ctx.Data["NextPage"] = page + 1
	ctx.Data["PreviousPage"] = page - 1
	ctx.Data["Title"] = "客户消息待关联"
	ctx.Data["PageIsAdminPortalMappings"] = true
	ctx.HTML(200, "admin/odm/message_mappings")
}
func PortalAssociateMapping(ctx *context.Context) {
	id, err := strconv.ParseInt(ctx.FormTrim("project_id"), 10, 64)
	if err != nil || id <= 0 {
		ctx.HTTPError(422, "请填写有效的销售项目ID")
		return
	}
	if err = odm_service.AssociatePortalRequirement(ctx, ctx.Doer, ctx.FormTrim("requirement_id"), id); err != nil {
		portalUIError(ctx, err)
		return
	}
	ctx.Flash.Success("外部需求已关联，后台将继续处理消息")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/message-mappings")
}
