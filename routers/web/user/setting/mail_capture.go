// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	mail_model "gitea.dev/models/mail"
	"gitea.dev/services/context"
	mail_service "gitea.dev/services/mail"
	odm_service "gitea.dev/services/odm"

	"github.com/google/uuid"
)

func mailCaptureURL(opts mail_service.ListOptions, messageID, leadID int64) string {
	u, _ := url.Parse(mailWorkspaceURL(opts, messageID))
	values := u.Query()
	values.Set("capture_lead_id", strconv.FormatInt(leadID, 10))
	u.RawQuery = values.Encode()
	return u.String()
}

func publishMailCapture(ctx *context.Context, message *mail_model.Message, opts mail_service.ListOptions, view odm_service.MailBusinessContext) bool {
	links := make(map[int64]string, len(view.LeadLinks))
	for _, lead := range view.LeadLinks {
		if allowed, err := odm_service.CanAddLeadFollowup(ctx, ctx.Doer, lead); err == nil && allowed &&
			odm_service.EnsureBusinessWritable(ctx, "lead", lead.ID) == nil {
			links[lead.ID] = mailCaptureURL(opts, message.ID, lead.ID)
		}
	}
	ctx.Data["MailCaptureLinks"] = links
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	canExtract := nav != nil && nav.HasPerm("odm:mail:demand-extract") &&
		len(links) > 0 && strings.TrimSpace(message.TextBody) != "" && odm_service.MailDemandAIEnabled(ctx, ctx.Doer)
	ctx.Data["MailDemandAvailable"] = canExtract
	if canExtract {
		ctx.Data["MailDemandRequestToken"] = uuid.NewString()
		ctx.Data["MailDemandMaxRunes"] = odm_service.MailDemandMaxRunes
	}
	leadID := ctx.FormInt64("capture_lead_id")
	if leadID <= 0 {
		return false
	}
	if links[leadID] == "" {
		ctx.Data["MailCaptureUnavailable"] = true
		return true
	}
	lead, attachments, err := odm_service.LeadMailCaptureOptions(ctx, ctx.Doer, message.ID, leadID)
	if err != nil {
		ctx.Data["MailCaptureUnavailable"] = true
		return true
	}
	ctx.Data["MailCaptureLead"] = lead
	ctx.Data["MailCaptureAttachments"] = attachments
	ctx.Data["MailCaptureToken"] = uuid.NewString()
	ctx.Data["MailCaptureMaxRunes"] = odm_service.LeadMailCaptureMaxRunes

	ctx.Data["MailPageURL"] = links[leadID]
	return true
}

func MailCaptureLead(ctx *context.Context) {
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil || !nav.Can("lead") {
		ctx.NotFound()
		return
	}
	messageID, leadID := ctx.PathParamInt64("id"), ctx.PathParamInt64("lead_id")
	ids := make([]int64, 0)
	for _, value := range ctx.FormStrings("attachment_ids") {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 || len(ids) >= mail_service.MaxAttachmentCount {
			mailCaptureFailure(ctx, messageID, leadID, odm_service.ErrLeadCaptureFiles)
			return
		}
		ids = append(ids, id)
	}
	err := odm_service.CaptureMailToLead(ctx, ctx.Doer, messageID, leadID, odm_service.LeadMailCaptureInput{
		Content: ctx.FormString("content"), ContentKind: ctx.FormTrim("content_kind"),
		AttachmentIDs: ids, RequestToken: ctx.FormTrim("request_token"),
		AIPreviewToken: ctx.FormTrim("ai_preview_token"),
	})
	if err != nil {
		mailCaptureFailure(ctx, messageID, leadID, err)
		return
	}
	ctx.Flash.Success("所选内容已归入线索")
	dest := mailWorkspaceURL(mailWorkspaceOptions(ctx), messageID)
	if ctx.Req.Header.Get(mailWorkspaceHeader) == "1" {
		ctx.JSON(http.StatusOK, map[string]string{"url": dest})
		return
	}
	ctx.Redirect(dest)
}

func mailCaptureFailure(ctx *context.Context, messageID, leadID int64, err error) {
	status := http.StatusBadRequest
	message := "归入线索失败，没有保存本次内容，请重试"
	switch {
	case errors.Is(err, mail_service.ErrNotFound):
		ctx.NotFound()
		return
	case errors.Is(err, odm_service.ErrLeadCaptureDenied):
		status, message = http.StatusForbidden, err.Error()
	case errors.Is(err, odm_service.ErrLeadCaptureEmpty), errors.Is(err, odm_service.ErrLeadCaptureText),
		errors.Is(err, odm_service.ErrLeadCaptureFiles), errors.Is(err, odm_service.ErrLeadCaptureExists),
		errors.Is(err, odm_service.ErrLeadCaptureToken), errors.Is(err, odm_service.ErrMailDemandExpired):
		message = err.Error()
	default:
		status = http.StatusInternalServerError
	}
	if ctx.Req.Header.Get(mailWorkspaceHeader) == "1" {
		ctx.JSON(status, map[string]string{"message": message})
		return
	}
	ctx.Flash.Error(message)
	ctx.Redirect(mailCaptureURL(mailWorkspaceOptions(ctx), messageID, leadID))
}

// MailPreviewDemand only generates a preview. The separate capture form is
// still the only route that can add follow-up text or attachments.
func MailPreviewDemand(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil || !nav.Can("lead") {
		ctx.NotFound()
		return
	}
	out, err := odm_service.PreviewMailDemand(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.PathParamInt64("lead_id"), ctx.FormTrim("request_token"))
	if err == nil {
		ctx.JSON(http.StatusOK, out)
		return
	}
	status, message := http.StatusBadGateway, "AI 暂不可用，请稍后重试或手工整理"
	switch {
	case errors.Is(err, mail_service.ErrNotFound):
		ctx.NotFound()
		return
	case errors.Is(err, odm_service.ErrMailDemandDisabled), errors.Is(err, odm_service.ErrLeadCaptureDenied):
		status, message = http.StatusForbidden, err.Error()
	case errors.Is(err, odm_service.ErrLeadCaptureToken):
		status, message = http.StatusBadRequest, err.Error()
	case errors.Is(err, odm_service.ErrMailDemandNoText):
		status, message = http.StatusUnprocessableEntity, err.Error()
	case errors.Is(err, odm_service.ErrMailDemandResponse):
		message = err.Error()
	case errors.Is(err, odm_service.ErrAIAssistantBusy):
		status, message = http.StatusTooManyRequests, "AI 服务繁忙，请稍后重试"
	}
	ctx.JSON(status, map[string]string{"message": message})
}
