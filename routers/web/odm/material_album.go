// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"mime/multipart"
	"strings"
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

var (
	errMaterialAlbumRequest = errors.New("无法读取上传文件，请检查文件大小限制后重新选择")
	errMaterialAlbumEmpty   = errors.New("请选择要上传的图片或视频")
)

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

// materialAlbumURL returns the material detail page at its album panel.
func materialAlbumURL(id int64) string { return materialURL(id) + "#album" }

// materialAlbumDone reports the result after a maintenance POST. The flash
// survives the redirect, so it is set without the current-render flag.
func materialAlbumDone(ctx *context.Context, id int64, err error, success string) {
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success(success)
	}
	ctx.Redirect(materialAlbumURL(id))
}

// MaterialAlbumUpload adds images and MP4 videos to the material album.
func MaterialAlbumUpload(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if !strings.HasPrefix(ctx.Req.Header.Get("Content-Type"), "multipart/form-data") {
		materialAlbumDone(ctx, id, errMaterialAlbumEmpty, "")
		return
	}
	if err := ctx.Req.ParseMultipartForm(8 << 20); err != nil {
		materialAlbumDone(ctx, id, errMaterialAlbumRequest, "")
		return
	}
	var images, videos []*multipart.FileHeader
	if ctx.Req.MultipartForm != nil {
		images = ctx.Req.MultipartForm.File["images"]
		videos = ctx.Req.MultipartForm.File["videos"]
	}
	err := odm_service.AddMaterialMedia(ctx, ctx.Doer, id, images, videos)
	materialAlbumDone(ctx, id, err, "已上传到相册")
}

// MaterialAlbumCover makes an album image the material cover.
func MaterialAlbumCover(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	err := odm_service.SetMaterialCover(ctx, ctx.Doer, id, ctx.PathParamInt64("attachmentID"))
	materialAlbumDone(ctx, id, err, "已设为封面")
}

// MaterialAlbumCaption saves the caption of an album item.
func MaterialAlbumCaption(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	err := odm_service.UpdateMaterialMediaCaption(ctx, ctx.Doer, id, ctx.PathParamInt64("attachmentID"), ctx.FormString("caption"))
	materialAlbumDone(ctx, id, err, "说明已保存")
}

// MaterialAlbumDelete removes an album image or video.
func MaterialAlbumDelete(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	err := odm_service.DeleteMaterialMedia(ctx, ctx.Doer, id, ctx.PathParamInt64("attachmentID"))
	materialAlbumDone(ctx, id, err, "已从相册删除")
}
