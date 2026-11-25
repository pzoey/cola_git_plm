// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"gitea.dev/modules/httplib"
	"gitea.dev/modules/storage"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// ProjectAttachmentDownload streams a project attachment through the permission gate.
// preview=1 serves inline for browser preview; otherwise the file is downloaded.
func ProjectAttachmentDownload(ctx *context.Context) {
	attachment, err := odm_service.GetReadableProjectAttachment(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.PathParamInt64("attachmentID"))
	if err != nil {
		ctx.NotFound()
		return
	}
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
}
