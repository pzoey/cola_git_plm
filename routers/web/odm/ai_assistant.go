// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/log"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func AIAssistantStatus(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	visible, followup, reason, err := odm_service.AIAssistantStatus(ctx, ctx.Doer, ctx.FormInt64("lead_id"))
	if err != nil {
		assistantError(ctx, err)
		return
	}
	response := map[string]any{"visible": visible, "followup": followup, "reason": reason}
	if visible {
		cfg, enabled, err := odm_model.GetAIAssistantSettings(ctx)
		if err != nil { assistantError(ctx, err); return }
		if enabled && cfg.AllowsAccount(ctx.Doer.ID) {
			response["forms"], response["imports"] = cfg.FormPrefill, cfg.BatchImport
		}
	}
	ctx.JSON(http.StatusOK, response)
}

func AIAssistantLeadPreview(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	var input struct {
		Message string `json:"message"`
	}
	if !readAssistantJSON(ctx, &input) {
		return
	}
	preview, err := odm_service.PreviewAILeadFollowup(ctx, ctx.Doer, ctx.PathParamInt64("id"), input.Message)
	if err != nil {
		assistantError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, preview)
}

func AIAssistantLeadConfirm(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	var input struct {
		Token string `json:"token"`
	}
	if !readAssistantJSON(ctx, &input) {
		return
	}
	if err := odm_service.ConfirmAILeadFollowup(ctx, ctx.Doer, ctx.PathParamInt64("id"), input.Token); err != nil {
		assistantError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, map[string]bool{"saved": true})
}

func readAssistantJSON(ctx *context.Context, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(ctx.Resp, ctx.Req.Body, 32768))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil || dec.Decode(new(any)) != io.EOF {
		ctx.JSON(http.StatusBadRequest, map[string]string{"error": "请求格式无效"})
		return false
	}
	return true
}

func assistantError(ctx *context.Context, err error) {
	status, message := http.StatusInternalServerError, "AI 助手暂不可用，请检查后台 AI 服务配置或稍后重试"
	switch {
	case errors.Is(err, odm_service.ErrAIAssistantForbidden):
		status, message = http.StatusForbidden, err.Error()
	case errors.Is(err, odm_service.ErrAIAssistantInput):
		status, message = http.StatusUnprocessableEntity, err.Error()
	case errors.Is(err, odm_service.ErrAIAssistantNoDraft):
		status, message = http.StatusUnprocessableEntity, "未生成有效草稿。可补充跟进要点；详细原因见站点管理的 AI 日志。"
	case errors.Is(err, odm_service.ErrAIAssistantDraftExpired):
		status, message = http.StatusConflict, err.Error()
	case errors.Is(err, odm_service.ErrAIAssistantBusy):
		status, message = http.StatusTooManyRequests, err.Error()
	default:
		log.Warn("ODM AI assistant request failed: %v", err)
	}
	ctx.JSON(status, map[string]string{"error": message})
}
