// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"encoding/json"
	"errors"
	"net/http"

	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func AIAssistantFormPreview(ctx *context.Context) {
	serveAIFormPreview(ctx, nil)
}

func aiListImportPreview(spec func(*context.Context) *listImport) func(*context.Context) {
	return func(ctx *context.Context) { serveAIFormPreview(ctx, spec(ctx)) }
}

func serveAIFormPreview(ctx *context.Context, spec *listImport) {
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	ctx.Req.Body = http.MaxBytesReader(ctx.Resp, ctx.Req.Body, odm_service.AIFormFileLimit+(1<<20))
	if err:=ctx.Req.ParseMultipartForm(1<<20); err!=nil {
		ctx.JSON(http.StatusBadRequest,map[string]string{"error":"资料无法读取，文件不得超过 5 MB"})
		return
	}
	defer ctx.Req.MultipartForm.RemoveAll()
	title, importPath := ctx.FormTrim("title"), ""
	if spec != nil { title, importPath = spec.Title, spec.ListPath }
	if err := odm_service.CheckAIFormAction(ctx, ctx.Doer.ID, title, importPath); err != nil {
		if errors.Is(err, odm_service.ErrAIAssistantForbidden) {
			ctx.JSON(http.StatusForbidden, map[string]string{"error":"后台未给当前账号或业务对象开通 AI 录入"})
		} else {
			assistantError(ctx, err)
		}
		return
	}
	var fileText string
	var structured *odm_service.AIFormStructuredSource
	file,header,err:=ctx.Req.FormFile("document")
	switch {
	case err == nil:
		defer file.Close()
		if spec == nil {
			fileText, err = odm_service.AIFormSource(header.Filename, file)
		} else {
			fileText, structured, err = odm_service.AIFormBatchSource(header.Filename, file)
		}
		if err!=nil {ctx.JSON(http.StatusUnprocessableEntity,map[string]string{"error":err.Error()});return}
	case !errors.Is(err,http.ErrMissingFile):
		ctx.JSON(http.StatusBadRequest,map[string]string{"error":"无法读取资料文件"})
		return
	}
	var fields []odm_service.AIFormField
	if spec!=nil {
		fields=make([]odm_service.AIFormField,0,len(spec.Fields))
		for _,f:=range spec.Fields {
			fields=append(fields,odm_service.AIFormField{Key:f.Key,Label:f.Label,Required:f.Required})
		}
	} else if json.Unmarshal([]byte(ctx.FormString("fields")),&fields)!=nil {
		ctx.JSON(http.StatusBadRequest,map[string]string{"error":"表单字段格式无效"})
		return
	}
	draft,err:=odm_service.NormalizeAIForm(ctx,ctx.Doer.ID,title,importPath,ctx.FormString("text"),fileText,structured,fields)
	if errors.Is(err,odm_service.ErrAIAssistantForbidden) || errors.Is(err,odm_service.ErrAIAssistantBusy) {
		assistantError(ctx,err)
		return
	}
	if err!=nil {
		ctx.JSON(http.StatusUnprocessableEntity,map[string]string{"error":err.Error()})
		return
	}
	ctx.JSON(http.StatusOK,draft)
}
