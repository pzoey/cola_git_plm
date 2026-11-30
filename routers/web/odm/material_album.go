// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/modules/httplib"
	"gitea.dev/modules/storage"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// T21 material album media. /odm/material-media/ is outside the material menu
// guard (see services/odm/menu_route.go), so pickers on product, workspace,
// inquiry and requirement pages can show covers to accounts without the
// 物料库 menu. Each request still checks the material's data permission.

// MaterialMediaThumb serves the cached thumbnail of an album image.
func MaterialMediaThumb(ctx *context.Context) {
	a, err := odm_service.GetReadableMaterialMedia(ctx, ctx.Doer, ctx.PathParamInt64("attachmentID"))
	if err != nil {
		ctx.NotFound()
		return
	}
	file, err := odm_service.OpenMaterialThumbnail(a)
	if err != nil {
		ctx.NotFound()
		return
	}
	defer file.Close()
	httplib.ServeUserContentByFile(ctx.Req, ctx.Resp, file, httplib.ServeHeaderOptions{
		Filename:           a.Name + ".png",
		ContentDisposition: httplib.ContentDispositionInline,
		ContentType:        "image/png",
		CacheDuration:      5 * time.Minute,
	})
}

// MaterialMediaView serves an album image or MP4 video inline for the preview.
func MaterialMediaView(ctx *context.Context) {
	a, err := odm_service.GetReadableMaterialMedia(ctx, ctx.Doer, ctx.PathParamInt64("attachmentID"))
	if err != nil {
		ctx.NotFound()
		return
	}
	file, err := storage.Attachments.Open(a.RelativePath())
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	defer file.Close()
	httplib.ServeUserContentByFile(ctx.Req, ctx.Resp, file, httplib.ServeHeaderOptions{
		Filename:           a.Name,
		ContentDisposition: httplib.ContentDispositionInline,
		ContentType:        a.MIME,
	})
}
