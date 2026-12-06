// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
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
			actions, e := odm_service.AIBusinessCatalog(ctx,ctx.Doer,cfg,followup,nil)
			if e != nil { assistantError(ctx,e); return }
			response["actions"] = actions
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

func AIBusinessChatRoute(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	if ctx.Doer == nil {
		assistantError(ctx, odm_service.ErrAIAssistantForbidden)
		return
	}
	visible, _, _, err := odm_service.AIAssistantStatus(ctx, ctx.Doer, 0)
	if err != nil || !visible {
		if err == nil {
			err = odm_service.ErrAIAssistantForbidden
		}
		assistantError(ctx, err)
		return
	}
	bad := func(message string) {ctx.JSON(http.StatusUnprocessableEntity, map[string]string{"error":message})}
	ctx.Req.Body = http.MaxBytesReader(ctx.Resp, ctx.Req.Body, 16<<20)
	if err := ctx.Req.ParseMultipartForm(2 << 20); err != nil {
		bad("资源请求格式错误或超过总大小限制")
		return
	}
	defer ctx.Req.MultipartForm.RemoveAll()
	input := ctx.Req.MultipartForm.Value
	first := func(key string) string {
		if len(input[key]) > 0 {
			return strings.TrimSpace(input[key][0])
		}
		return ""
	}
	files := ctx.Req.MultipartForm.File["resources"]
	message, prior, current := first("message"), first("prior"), first("current")
	if len(files) > 4 || len(message) > 8000 || len(prior) > 4800 || len(current) > 150 || len(input["ready"]) > 20 ||
		(message == "" && len(files) == 0) {
		bad("请发送文字或最多 4 个资料；内容过长时请分批发送")
		return
	}
	documents := make([]string,len(files))
	var images []string
	var hint strings.Builder
	total := 0
	for index, header := range files {
		f, err := header.Open()
		if err != nil {
			bad("无法打开资源："+header.Filename)
			return
		}
		data, err := io.ReadAll(io.LimitReader(f, odm_service.AIFormFileLimit+1))
		f.Close()
		total += len(data)
		if err != nil || len(data) > odm_service.AIFormFileLimit || total > 15<<20 {
			bad("单个资源最多 5 MB，合计最多 15 MB")
			return
		}
		name := []rune(filepath.Base(header.Filename))
		name = name[:min(len(name),120)]
		switch mime := http.DetectContentType(data); mime {
		case "image/png", "image/jpeg", "image/webp":
			images = append(images, odm_service.AIChatImage(mime,data))
			hint.WriteString("截图："+string(name)+"\n")
		default:
			content, e := odm_service.AIFormSource(header.Filename, bytes.NewReader(data))
			if e != nil {
				bad(string(name)+"："+e.Error())
				return
			}
			documents[index] = content
			sample := []rune(content)
			hint.WriteString("文件："+string(name)+"\n"+string(sample[:min(len(sample),250)])+"\n")
		}
	}
	imageText := ""
	if len(images) > 0 {
		imageText, err = odm_service.ReadAIBusinessScreenshots(ctx, ctx.Doer.ID, images)
		if err != nil {
			if errors.Is(err, odm_service.ErrAIAssistantBusy) {
				assistantError(ctx, err)
				return
			}
			log.Warn("ODM AI business screenshot processing failed: %v", err)
			bad("截图未能识别。请检查后台的截图识别模型，换一张清晰截图，或直接粘贴图片中的文字。")
			return
		}
		sample := []rune(imageText)
		hint.WriteString("截图摘录："+string(sample[:min(len(sample),500)]))
	}
	decision, err := odm_service.RouteAIBusinessChat(ctx, ctx.Doer, ctx.FormInt64("lead_id"), input["ready"], current, message, prior, hint.String())
	if err != nil {
		assistantError(ctx, err)
		return
	}
	decision.ImageText = imageText
	ctx.JSON(http.StatusOK, map[string]any{"decision":decision,"documents":documents})
}

type aiBusinessTopicState struct {
	Action string `json:"action"`
	Title string `json:"title"`
	Anchor string `json:"anchor"`
	NeedsSheet bool `json:"needs_sheet"`
	Messages []struct {
		Role string `json:"role"`
		Text string `json:"text"`
	} `json:"messages"`
	Sources []string `json:"sources"`
}

func allowBusinessTopics(ctx *context.Context) bool {
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	ok, _, _, err := odm_service.AIAssistantStatus(ctx, ctx.Doer, 0)
	if !ok || err != nil {
		if err == nil {
			err = odm_service.ErrAIAssistantForbidden
		}
		assistantError(ctx,err)
		return false
	}
	return true
}

func AIBusinessTopicList(ctx *context.Context) {
	if !allowBusinessTopics(ctx) {
		return
	}
	rows, err := odm_model.ListAIBusinessTopics(ctx,ctx.Doer.ID)
	if err != nil {
		assistantError(ctx,err)
		return
	}
	type payload struct {
		ID int64 `json:"id"`
		Revision int64 `json:"revision"`
		State aiBusinessTopicState `json:"state"`
	}
	out := make([]payload,0,len(rows))
	for _, row := range rows {
		var state aiBusinessTopicState
		if err := json.Unmarshal([]byte(row.Payload),&state); err != nil {
			assistantError(ctx,err)
			return
		}
		out = append(out, payload{row.ID,row.Revision,state})
	}
	ctx.JSON(http.StatusOK,out)
}

func AIBusinessTopicSave(ctx *context.Context) {
	if !allowBusinessTopics(ctx) {
		return
	}
	var input struct {
		ID int64 `json:"id"`
		Revision int64 `json:"revision"`
		State aiBusinessTopicState `json:"state"`
	}
	bad := func(text string) {ctx.JSON(http.StatusUnprocessableEntity,map[string]string{"error":text})}
	dec := json.NewDecoder(http.MaxBytesReader(ctx.Resp,ctx.Req.Body,256<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.ID < 0 || input.Revision < 0 ||
		(input.ID > 0 && input.Revision == 0) || len(input.State.Title) > 160 || len(input.State.Action) > 150 ||
		len(input.State.Anchor) > 1500 || len(input.State.Messages) > 40 || len(input.State.Sources) > 64 {
		bad("话题内容超过长度限制或格式错误。")
		return
	}
	sourceBytes := 0
	for _, source := range input.State.Sources {
		sourceBytes += len(source)+1
	}
	if sourceBytes > 24000 {
		bad("话题资料过多，请另开话题。")
		return
	}
	for _, message := range input.State.Messages {
		if (message.Role!="ai" && message.Role!="user") || len(message.Text) > 9600 {
			bad("会话消息格式错误。")
			return
		}
	}
	encoded,err := json.Marshal(input.State)
	if err != nil {
		assistantError(ctx,err)
		return
	}
	topic := &odm_model.AIBusinessTopic{ID:input.ID,UserID:ctx.Doer.ID,Revision:input.Revision,Payload:string(encoded)}
	saved, err := odm_model.SaveAIBusinessTopic(ctx,topic)
	if err != nil {
		assistantError(ctx,err)
		return
	}
	if !saved {
		ctx.JSON(http.StatusConflict,map[string]string{"error":"话题已在其他页面更新，或已达 12 个话题上限。请刷新或删除不用的话题。"})
		return
	}
	ctx.JSON(http.StatusOK,topic)
}

func AIBusinessTopicDelete(ctx *context.Context) {
	if !allowBusinessTopics(ctx) {
		return
	}
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.JSON(http.StatusBadRequest,map[string]string{"error":"无效的话题编号"})
		return
	}
	if err := odm_model.DeleteAIBusinessTopic(ctx,ctx.Doer.ID,id); err != nil {
		assistantError(ctx,err)
		return
	}
	ctx.JSON(http.StatusOK,map[string]bool{"deleted":true})
}

func AIBusinessToolPreview(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control","no-store")
	var input struct {
		Tool string `json:"tool"`
		Message string `json:"message"`
	}
	dec:=json.NewDecoder(http.MaxBytesReader(ctx.Resp,ctx.Req.Body,64<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&input)!=nil || dec.Decode(new(any))!=io.EOF {
		ctx.JSON(http.StatusBadRequest,map[string]string{"error":"业务工具请求格式无效"})
		return
	}
	result, err := odm_service.PreviewBusinessToolWithAI(ctx,ctx.Doer,input.Tool,input.Message)
	if err!=nil {assistantError(ctx,err);return}
	ctx.JSON(http.StatusOK,result)
}

func AIBusinessReviewPage(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control","no-store")
	ctx.Resp.Header().Set("Referrer-Policy","no-referrer")
	ctx.Data["Title"]="确认机会点草稿"
	ctx.HTML(http.StatusOK,templates.TplName("odm/business_tool_review"))
}

func AIBusinessReviewPreview(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control","no-store")
	var input struct {Token string `json:"token"`}
	if !readAssistantJSON(ctx,&input) {return}
	result,err:=odm_service.ReviewOpportunityToolDraft(ctx,ctx.Doer,input.Token)
	if err!=nil {assistantError(ctx,err);return}
	ctx.JSON(http.StatusOK,result)
}

func AIBusinessReviewConfirm(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control","no-store")
	// The MCP credential can mint a draft, but cannot confirm it. Only the
	// signed-in web session can authorize the business write.
	if ctx.Data["AuthedMethod"] != "session" || ctx.Req.Header.Get("Authorization") != "" {
		ctx.JSON(http.StatusForbidden,map[string]string{"error":"请登录 ColaFlow 网页，亲自核对并确认草稿。"})
		return
	}
	var input struct {Token string `json:"token"`}
	if !readAssistantJSON(ctx,&input) {return}
	row,err:=odm_service.ConfirmOpportunityToolDraft(ctx,ctx.Doer,input.Token)
	if err!=nil {assistantError(ctx,err);return}
	ctx.JSON(http.StatusOK,map[string]any{"id":row.ID,"approved":row.IsApproved,
		"url":fmt.Sprintf("%s/odm/projects/%d",setting.AppSubURL,row.ID)})
}
