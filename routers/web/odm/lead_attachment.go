// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/httplib"
	"gitea.dev/modules/storage"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// LeadAttachmentDownload rechecks the lead's permissions on every download.
// It never serves an original mailbox file or an unauthenticated storage URL.
func LeadAttachmentDownload(ctx *context.Context) {
	leadID, id := ctx.PathParamInt64("id"), ctx.PathParamInt64("attachment_id")
	if _, err := odm_service.GetReadableLead(ctx, ctx.Doer, leadID); err != nil {
		ctx.NotFound()
		return
	}
	item := new(odm_model.LeadAttachment)
	has, err := db.GetEngine(ctx).Where("id = ? AND lead_id = ?", id, leadID).Get(item)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if !has || storage.Attachments == nil {
		ctx.NotFound()
		return
	}
	file, err := storage.Attachments.Open(item.RelativePath())
	if err != nil {
		ctx.NotFound()
		return
	}
	defer file.Close()
	ctx.SetServeHeaders(httplib.ServeHeaderOptions{
		Filename: item.Name, ContentType: "application/octet-stream", ContentDisposition: httplib.ContentDispositionAttachment,
	})
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")
	http.ServeContent(ctx.Resp, ctx.Req, item.Name, item.CreatedAt, file)
}
