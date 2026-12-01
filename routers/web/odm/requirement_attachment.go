// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"html/template"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/httplib"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// Multipart parsing uses disk-backed temporary files beyond 8 MiB; net/http
// removes them when the request ends. Never persist pending uploads on our own.
func readRequirementUploads(ctx *context.Context) ([]*multipart.FileHeader, []int64, bool) {
	if strings.HasPrefix(ctx.Req.Header.Get("Content-Type"), "multipart/form-data") {
		if err := ctx.Req.ParseMultipartForm(8 << 20); err != nil {
			ctx.HTTPError(http.StatusBadRequest, "无法读取上传文件，请检查请求大小限制后重新选择附件")
			return nil, nil, false
		}
	} else if err := ctx.Req.ParseForm(); err != nil {
		ctx.HTTPError(http.StatusBadRequest, "工作事项表单无效")
		return nil, nil, false
	}
	var files []*multipart.FileHeader
	if ctx.Req.MultipartForm != nil {
		files = ctx.Req.MultipartForm.File["attachments"]
	}
	ids := make([]int64, 0)
	for _, value := range ctx.Req.Form["remove_attachment_ids"] {
		id, err := strconv.ParseInt(value, 10, 64)
		if err != nil || id <= 0 {
			ctx.HTTPError(http.StatusBadRequest, "附件移除参数无效")
			return nil, nil, false
		}
		ids = append(ids, id)
	}
	if len(files) > 0 {
		ctx.Data["ReselectRequirementFiles"] = true
		// T16: the names are listed when the form is shown again after a
		// failed save, because a browser cannot refill a file input.
		names := make([]string, 0, len(files))
		for _, file := range files {
			if file != nil {
				names = append(names, file.Filename)
			}
		}
		ctx.Data["ReselectRequirementFileNames"] = names
	}
	return files, ids, true
}

func addRequirementContentFields(ctx *context.Context, item *odm_model.ProjectRequirement, input odm_service.RequirementInput) bool {
	// This HTML is escaped for historical plain text, and allowlist-sanitized for
	// rich text, including validation-error input. Never trust posted HTML.
	ctx.Data["RequirementEditorHTML"] = template.HTML(odm_service.RequirementDescriptionForDisplay(input.Description, input.DescriptionFormat))
	ctx.Data["RequirementAttachmentEnabled"] = setting.Attachment.Enabled
	ctx.Data["RequirementAttachmentTypes"] = strings.ReplaceAll(setting.Attachment.AllowedTypes, "|", ",")
	ctx.Data["RequirementAttachmentMaxFiles"] = setting.Attachment.MaxFiles
	ctx.Data["RequirementAttachmentMaxSize"] = setting.Attachment.MaxSize
	if item != nil {
		attachments, err := odm_service.RequirementAttachmentsForDisplay(ctx, item.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return false
		}
		ctx.Data["RequirementAttachments"] = attachments
	}
	return true
}

func RequirementAttachmentDownload(ctx *context.Context) {
	attachment, err := odm_service.GetReadableRequirementAttachment(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.PathParamInt64("attachmentID"))
	if err != nil {
		ctx.NotFound()
		return
	}
	// Always stream through the permission gate, including object storage. A
	// permanent direct-storage URL must never bypass subsequent access changes.
	file, err := storage.Attachments.Open(attachment.RelativePath())
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	defer file.Close()
	disposition := httplib.ContentDispositionAttachment
	if ctx.FormBool("preview") {
		disposition = httplib.ContentDispositionInline
	}
	httplib.ServeUserContentByFile(ctx.Req, ctx.Resp, file, httplib.ServeHeaderOptions{Filename: attachment.Name, ContentDisposition: disposition})
	// The native serving helper requires private cache revalidation (max-age=0).
}
