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

func MailPreviewReaderAI(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil || !nav.Can("mail") {
		ctx.NotFound()
		return
	}
	out, err := odm_service.PreviewMailReaderAI(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.FormTrim("action"))
	if err == nil {
		ctx.JSON(http.StatusOK, out)
		return
	}
	status, message := http.StatusBadGateway, "AI 暂不可用，请稍后重试。你仍可阅读原文"
	switch {
	case errors.Is(err, mail_service.ErrNotFound):
		ctx.NotFound()
		return
	case errors.Is(err, odm_service.ErrMailReaderAIDisabled):
		status, message = http.StatusForbidden, err.Error()
	case errors.Is(err, odm_service.ErrMailReaderAIAction):
		status, message = http.StatusBadRequest, err.Error()
	case errors.Is(err, odm_service.ErrMailReaderAINoText):
		status, message = http.StatusUnprocessableEntity, err.Error()
	case errors.Is(err, odm_service.ErrMailReaderAIResponse):
		message = err.Error()
	case errors.Is(err, odm_service.ErrAIAssistantBusy):
		status, message = http.StatusTooManyRequests, "AI 服务繁忙，请稍后重试"
	}
	ctx.JSON(status, map[string]string{"message": message})
}

func MailPreviewAIReply(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil || !nav.Can("mail") {
		ctx.NotFound()
		return
	}
	out, err := odm_service.PreviewMailAIReply(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.FormTrim("points"))
	if err == nil {
		ctx.JSON(http.StatusOK, out)
		return
	}
	status, message := http.StatusBadGateway, "AI 暂不可用，可继续手动撰写"
	switch {
	case errors.Is(err, mail_service.ErrNotFound):
		ctx.NotFound()
		return
	case errors.Is(err, odm_service.ErrMailReaderAIDisabled):
		status, message = http.StatusForbidden, err.Error()
	case errors.Is(err, odm_service.ErrMailAIReplyInput), errors.Is(err, odm_service.ErrMailReaderAINoText):
		status, message = http.StatusUnprocessableEntity, err.Error()
	case errors.Is(err, odm_service.ErrAIAssistantBusy):
		status, message = http.StatusTooManyRequests, "AI 服务繁忙，可继续手动撰写"
	}
	ctx.JSON(status, map[string]string{"message": message})
}
