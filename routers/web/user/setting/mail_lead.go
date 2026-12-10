// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	mail_model "gitea.dev/models/mail"
	"gitea.dev/services/context"
	mail_service "gitea.dev/services/mail"
	odm_service "gitea.dev/services/odm"
)

func mailLeadPickerURL(opts mail_service.ListOptions, messageID int64, query string, page int) string {
	// mailWorkspaceURL builds this local URL only from validated form fields.
	u, _ := url.Parse(mailWorkspaceURL(opts, messageID))
	values := u.Query()
	values.Set("lead_picker", "true")
	if query != "" {
		values.Set("lead_q", query)
	}
	if page > 1 {
		values.Set("lead_page", strconv.Itoa(page))
	}
	u.RawQuery = values.Encode()
	return u.String()
}

func mailLeadQuery(ctx *context.Context) string {
	q := []rune(ctx.FormTrim("lead_q"))
	return string(q[:min(len(q), 120)])
}

func publishMailRelations(ctx *context.Context, m *mail_model.Message, opts mail_service.ListOptions) {
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil {
		return
	}
	canMatch := nav.HasPerm("odm:mail:contact-match")
	showLinks := nav.Can("lead")
	canLink := showLinks && nav.HasPerm("odm:mail:lead-link")
	view, err := odm_service.GetMailBusinessContext(ctx, ctx.Doer, m, canMatch, showLinks)
	ctx.Data["MailBusiness"] = view
	if err != nil {
		ctx.Data["MailBusinessError"] = true
		return
	}
	if showLinks && view.Matched && view.Customer != nil && nav.HasPerm("odm:mail:lead-capture") &&
		publishMailCapture(ctx, m, opts, view) {
		return
	}
	if !canLink || !view.Matched || view.Customer == nil {
		return
	}
	ctx.Data["MailLeadPickerOpenURL"] = mailLeadPickerURL(opts, m.ID, "", 1)
	if !ctx.FormBool("lead_picker") {
		return
	}
	query := mailLeadQuery(ctx)
	page := min(100000, max(1, ctx.FormInt("lead_page")))
	leads, total, err := odm_service.ListMailLeadCandidates(ctx, ctx.Doer, m, view, query, page)
	if err != nil {
		ctx.Data["MailBusinessError"] = true
		return
	}
	ctx.Data["MailLeadPicker"] = true
	if nav.Can("mail") && nav.HasPerm("odm:mail:lead-recommend") && odm_service.MailReaderAIEnabled(ctx, ctx.Doer) {
		ctx.Data["MailLeadRecommendEnabled"] = true
		ctx.Data["MailLeadAICandidateLimit"] = odm_service.MailLeadAICandidateLimit
	}
	ctx.Data["MailLeadRows"] = leads
	ctx.Data["MailLeadQuery"] = query
	ctx.Data["MailLeadPage"] = page
	ctx.Data["MailPageURL"] = mailLeadPickerURL(opts, m.ID, query, page)
	if page > 1 {
		ctx.Data["MailLeadPrevious"] = mailLeadPickerURL(opts, m.ID, query, page-1)
	}
	if int64(page)*odm_service.MailLeadPageSize < total && page < 100000 {
		ctx.Data["MailLeadNext"] = mailLeadPickerURL(opts, m.ID, query, page+1)
	}
}

func mailRelationResult(ctx *context.Context, messageID int64, err error, success string) {
	switch {
	case err == nil:
		ctx.Flash.Success(success)
	case errors.Is(err, mail_service.ErrNotFound):
		ctx.NotFound()
		return
	case errors.Is(err, odm_service.ErrMailContactRequired), errors.Is(err, odm_service.ErrMailContactUnavailable), errors.Is(err, odm_service.ErrMailLeadSelection):
		ctx.Flash.Error(err.Error())
	default:
		ctx.HTTPError(http.StatusInternalServerError, "邮件关联操作未完成，请重试")
		return
	}
	ctx.Redirect(mailWorkspaceURL(mailWorkspaceOptions(ctx), messageID))
}

func MailConfirmContact(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	err := odm_service.ConfirmMailContact(ctx, ctx.Doer, id, ctx.FormInt64("contact_id"))
	mailRelationResult(ctx, id, err, "客户联系人匹配已确认")
}

func MailLeadLink(ctx *context.Context) {
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil || !nav.Can("lead") {
		ctx.NotFound()
		return
	}
	id := ctx.PathParamInt64("id")
	fields := ctx.FormStrings("lead_ids")
	if len(fields) > odm_service.MailLeadPageSize {
		mailRelationResult(ctx, id, odm_service.ErrMailLeadSelection, "")
		return
	}
	ids := make([]int64, 0, len(fields))
	for _, value := range fields {
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n <= 0 {
			mailRelationResult(ctx, id, odm_service.ErrMailLeadSelection, "")
			return
		}
		ids = append(ids, n)
	}
	err := odm_service.SetMailLeadLinks(ctx, ctx.Doer, id, ids, false)
	mailRelationResult(ctx, id, err, "线索已关联")
}

func MailPreviewLeadSuggestions(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil || !nav.Can("mail") || !nav.Can("lead") {
		ctx.NotFound()
		return
	}
	out, err := odm_service.PreviewMailLeadSuggestions(ctx, ctx.Doer, ctx.PathParamInt64("id"), mailLeadQuery(ctx))
	if err == nil {
		ctx.JSON(http.StatusOK, out)
		return
	}
	status, message := http.StatusBadGateway, "AI 暂不可用，可继续手动关联"
	switch {
	case errors.Is(err, mail_service.ErrNotFound):
		ctx.NotFound()
		return
	case errors.Is(err, odm_service.ErrMailReaderAIDisabled):
		status, message = http.StatusForbidden, err.Error()
	case errors.Is(err, odm_service.ErrMailContactRequired), errors.Is(err, odm_service.ErrMailReaderAINoText):
		status, message = http.StatusUnprocessableEntity, err.Error()
	case errors.Is(err, odm_service.ErrMailLeadAIResponse):
		message = err.Error()
	case errors.Is(err, odm_service.ErrAIAssistantBusy):
		status, message = http.StatusTooManyRequests, "AI 服务繁忙，可稍后重试或手动关联"
	}
	ctx.JSON(status, map[string]string{"message": message})
}

func MailLeadUnlink(ctx *context.Context) {
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil || !nav.Can("lead") {
		ctx.NotFound()
		return
	}
	id := ctx.PathParamInt64("id")
	err := odm_service.SetMailLeadLinks(ctx, ctx.Doer, id, []int64{ctx.PathParamInt64("lead_id")}, true)
	mailRelationResult(ctx, id, err, "已解除线索关联")
}
