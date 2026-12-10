// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"errors"
	"net/http"

	"gitea.dev/services/context"
	mail_service "gitea.dev/services/mail"
	odm_service "gitea.dev/services/odm"
)

func mailHistoryResult(ctx *context.Context, out *odm_service.MailAIResultHistory, err error) {
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")
	switch {
	case err == nil:
		ctx.JSON(http.StatusOK, out)
	case errors.Is(err, mail_service.ErrNotFound):
		ctx.NotFound()
	case errors.Is(err, odm_service.ErrMailReaderAIDisabled), errors.Is(err, odm_service.ErrMailDemandDisabled),
		errors.Is(err, odm_service.ErrLeadCaptureDenied):
		ctx.JSON(http.StatusForbidden, map[string]string{"message": err.Error()})
	case errors.Is(err, odm_service.ErrMailReaderAIAction), errors.Is(err, odm_service.ErrMailContactRequired):
		ctx.JSON(http.StatusBadRequest, map[string]string{"message": err.Error()})
	default:
		ctx.JSON(http.StatusInternalServerError, map[string]string{"message": "邮件 AI 历史结果暂不可用"})
	}
}

func mailTextHistory(ctx *context.Context, action string) {
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil || !nav.Can("mail") {
		ctx.NotFound()
		return
	}
	out, err := odm_service.MailReaderAIHistory(ctx, ctx.Doer, ctx.PathParamInt64("id"), max(0, ctx.FormInt64("result_id")), action)
	mailHistoryResult(ctx, out, err)
}

func MailReaderAIHistory(ctx *context.Context) {
	action := ctx.FormTrim("action")
	// Reply content has its own permission and route.
	if action != "translate" && action != "summarize" {
		mailHistoryResult(ctx, nil, odm_service.ErrMailReaderAIAction)
		return
	}
	mailTextHistory(ctx, action)
}

func MailReplyAIHistory(ctx *context.Context) {
	mailTextHistory(ctx, "reply")
}

func MailDemandAIHistory(ctx *context.Context) {
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil || !nav.Can("lead") {
		ctx.NotFound()
		return
	}
	out, err := odm_service.MailDemandAIHistory(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.PathParamInt64("lead_id"), max(0, ctx.FormInt64("result_id")))
	mailHistoryResult(ctx, out, err)
}

func MailLeadAIHistory(ctx *context.Context) {
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil || !nav.Can("mail") || !nav.Can("lead") {
		ctx.NotFound()
		return
	}
	out, err := odm_service.MailLeadAIHistory(ctx, ctx.Doer, ctx.PathParamInt64("id"), max(0, ctx.FormInt64("result_id")), mailLeadQuery(ctx))
	mailHistoryResult(ctx, out, err)
}
