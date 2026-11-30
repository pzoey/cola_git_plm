// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"  // decode GIF album images
	_ "image/jpeg" // decode JPEG album images
	"image/png"
	"io"
	"mime/multipart"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // decode WebP album images
)

const (
	// MaterialAlbumMaxItems limits the images and videos of one material.
	MaterialAlbumMaxItems = 50
	// materialThumbMaxSide is the longest side of a cached thumbnail.
	materialThumbMaxSide = 240
	// materialThumbMaxPixels refuses to decode oversized images.
	materialThumbMaxPixels = 40_000_000
	// materialMediaCaptionMaxLen is the column size of the caption.
	materialMediaCaptionMaxLen = 255
)

// T21 material album. The album is the material's own images and videos in
// odm_material_attachment (inquiry_id = 0 AND quote_id = 0); old images take
// part directly. Plain files (kind file) stay the material's attachments.

func countMaterialMediaKinds(items []*odm_model.MaterialAttachment) (album, files int) {
	for _, a := range items {
		if a.Kind == odm_model.MaterialMediaImage || a.Kind == odm_model.MaterialMediaVideo {
			album++
		} else {
			files++
		}
	}
	return album, files
}

// SplitMaterialMedia splits ListMaterialFiles(materialID, 0, 0) into album
// media and plain attachments, both in upload order.
func SplitMaterialMedia(items []*odm_model.MaterialAttachment) (album, files []*odm_model.MaterialAttachment) {
	album = make([]*odm_model.MaterialAttachment, 0, len(items))
	files = make([]*odm_model.MaterialAttachment, 0, len(items))
	for _, a := range items {
		if a.Kind == odm_model.MaterialMediaImage || a.Kind == odm_model.MaterialMediaVideo {
			album = append(album, a)
		} else {
			files = append(files, a)
		}
	}
	return album, files
}

// ResolveMaterialCovers sets CoverID on every material: the chosen cover when
// it is still an image of that material, otherwise its first image by ID, or
// 0. Lists, pickers and the detail page share this one rule.
func ResolveMaterialCovers(ctx context.Context, materials []*odm_model.Material) error {
	ids := make([]int64, 0, len(materials))
	seen := make(map[int64]bool, len(materials))
	for _, m := range materials {
		if m == nil || m.ID <= 0 || seen[m.ID] {
			continue
		}
		seen[m.ID] = true
		ids = append(ids, m.ID)
	}
	if len(ids) == 0 {
		return nil
	}
	images := make([]*odm_model.MaterialAttachment, 0)
	if err := db.GetEngine(ctx).Cols("id", "material_id").
		In("material_id", ids).
		And("inquiry_id = 0 AND quote_id = 0 AND kind = ?", odm_model.MaterialMediaImage).
		Asc("id").Find(&images); err != nil {
		return fmt.Errorf("读取物料封面失败: %w", err)
	}
	first := make(map[int64]int64, len(ids))
	owner := make(map[int64]int64, len(images))
	for _, a := range images {
		owner[a.ID] = a.MaterialID
		if first[a.MaterialID] == 0 {
			first[a.MaterialID] = a.ID
		}
	}
	for _, m := range materials {
		if m == nil {
			continue
		}
		if m.CoverAttachmentID > 0 && owner[m.CoverAttachmentID] == m.ID {
			m.CoverID = m.CoverAttachmentID
		} else {
			m.CoverID = first[m.ID]
		}
	}
	return nil
}

func setMaterialCoverColumn(ctx context.Context, materialID, attachmentID int64) error {
	_, err := db.GetEngine(ctx).ID(materialID).Cols("cover_attachment_id").
		Update(&odm_model.Material{CoverAttachmentID: attachmentID})
	return err
}

// getMaterialAlbumItem loads one album image or video of the material.
func getMaterialAlbumItem(ctx context.Context, materialID, attachmentID int64) (*odm_model.MaterialAttachment, error) {
	a := new(odm_model.MaterialAttachment)
	has, err := db.GetEngine(ctx).ID(attachmentID).Get(a)
	if err != nil {
		return nil, err
	}
	if !has || a.MaterialID != materialID || !a.IsAlbumMedia() {
		return nil, fmt.Errorf("图片或视频不属于当前物料")
	}
	return a, nil
}

// lockMaterialForAlbum locks the material row and checks the maintainer may
// edit it, the same rule as the material maintenance form.
func lockMaterialForAlbum(ctx context.Context, doer *user_model.User, materialID int64) (*odm_model.Material, error) {
	if err := lockInquiryMaterial(ctx, materialID); err != nil {
		return nil, err
	}
	return EnsureMaterialAccess(ctx, doer, materialID)
}

// AddMaterialMedia uploads album images and MP4 videos. One request is
// limited by [attachment] MAX_FILES and MAX_SIZE, the album by
// MaterialAlbumMaxItems.
func AddMaterialMedia(ctx context.Context, doer *user_model.User, materialID int64, images, videos []*multipart.FileHeader) error {
	if _, err := EnsureMaterialAccess(ctx, doer, materialID); err != nil {
		return err
	}
	if len(images)+len(videos) == 0 {
		return fmt.Errorf("请选择要上传的图片或视频")
	}
	if len(images)+len(videos) > setting.Attachment.MaxFiles {
		return fmt.Errorf("单次上传数量超过系统限制（%d 个）", setting.Attachment.MaxFiles)
	}
	added, err := storeMaterialFilesOfKind(images, doer.ID, odm_model.MaterialMediaImage)
	if err != nil {
		return err
	}
	clips, err := storeMaterialFilesOfKind(videos, doer.ID, odm_model.MaterialMediaVideo)
	if err != nil {
		cleanupMaterialFiles(added)
		return err
	}
	added = append(added, clips...)
	err = db.WithTx(ctx, func(tx context.Context) error {
		if _, err := lockMaterialForAlbum(tx, doer, materialID); err != nil {
			return err
		}
		count, err := db.GetEngine(tx).Where("material_id = ? AND inquiry_id = 0 AND quote_id = 0", materialID).
			In("kind", odm_model.MaterialMediaImage, odm_model.MaterialMediaVideo).
			Count(new(odm_model.MaterialAttachment))
		if err != nil {
			return err
		}
		if int(count)+len(added) > MaterialAlbumMaxItems {
			return fmt.Errorf("物料相册最多 %d 个图片或视频，当前已有 %d 个", MaterialAlbumMaxItems, count)
		}
		for _, a := range added {
			a.MaterialID = materialID
			if _, err := db.GetEngine(tx).Insert(a); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		cleanupMaterialFiles(added)
		return err
	}
	return nil
}

// SetMaterialCover makes one album image the cover of the material.
func SetMaterialCover(ctx context.Context, doer *user_model.User, materialID, attachmentID int64) error {
	return db.WithTx(ctx, func(tx context.Context) error {
		if _, err := lockMaterialForAlbum(tx, doer, materialID); err != nil {
			return err
		}
		a, err := getMaterialAlbumItem(tx, materialID, attachmentID)
		if err != nil {
			return err
		}
		if a.Kind != odm_model.MaterialMediaImage {
			return fmt.Errorf("只有图片可以设为封面")
		}
		return setMaterialCoverColumn(tx, materialID, a.ID)
	})
}

// UpdateMaterialMediaCaption saves the short caption of an album item.
func UpdateMaterialMediaCaption(ctx context.Context, doer *user_model.User, materialID, attachmentID int64, caption string) error {
	caption = strings.TrimSpace(caption)
	if !utf8.ValidString(caption) || strings.ContainsAny(caption, "\r\n\x00") {
		return fmt.Errorf("说明不能包含换行或无效字符")
	}
	if len(caption) > materialMediaCaptionMaxLen {
		return fmt.Errorf("说明过长，最多约 80 个汉字")
	}
	return db.WithTx(ctx, func(tx context.Context) error {
		if _, err := lockMaterialForAlbum(tx, doer, materialID); err != nil {
			return err
		}
		a, err := getMaterialAlbumItem(tx, materialID, attachmentID)
		if err != nil {
			return err
		}
		_, err = db.GetEngine(tx).ID(a.ID).Cols("caption").Update(&odm_model.MaterialAttachment{Caption: caption})
		return err
	})
}

// DeleteMaterialMedia removes an album item. Deleting the chosen cover clears
// it, so every entry falls back to the first remaining image.
func DeleteMaterialMedia(ctx context.Context, doer *user_model.User, materialID, attachmentID int64) error {
	var removed *odm_model.MaterialAttachment
	err := db.WithTx(ctx, func(tx context.Context) error {
		material, err := lockMaterialForAlbum(tx, doer, materialID)
		if err != nil {
			return err
		}
		a, err := getMaterialAlbumItem(tx, materialID, attachmentID)
		if err != nil {
			return err
		}
		if _, err := db.GetEngine(tx).ID(a.ID).Delete(new(odm_model.MaterialAttachment)); err != nil {
			return err
		}
		if material.CoverAttachmentID == a.ID {
			if err := setMaterialCoverColumn(tx, materialID, 0); err != nil {
				return err
			}
		}
		removed = a
		return nil
	})
	if err != nil {
		return err
	}
	cleanupMaterialFiles([]*odm_model.MaterialAttachment{removed})
	return nil
}

// GetReadableMaterialMedia loads an album image or video for viewing. Only
// the material's data permission is checked; the media routes stay outside
// the material menu guard so pickers on other pages can show them.
func GetReadableMaterialMedia(ctx context.Context, doer *user_model.User, attachmentID int64) (*odm_model.MaterialAttachment, error) {
	a := new(odm_model.MaterialAttachment)
	has, err := db.GetEngine(ctx).ID(attachmentID).Get(a)
	if err != nil {
		return nil, err
	}
	if !has || !a.IsAlbumMedia() {
		return nil, fmt.Errorf("图片或视频不存在")
	}
	if _, err := EnsureMaterialAccess(ctx, doer, a.MaterialID); err != nil {
		return nil, err
	}
	return a, nil
}

func materialThumbPath(a *odm_model.MaterialAttachment) string {
	return a.RelativePath() + ".thumb.png"
}

// OpenMaterialThumbnail opens the cached thumbnail of an album image, making
// it from the original on first use so old images need no re-upload.
func OpenMaterialThumbnail(a *odm_model.MaterialAttachment) (storage.Object, error) {
	if a == nil || a.Kind != odm_model.MaterialMediaImage {
		return nil, fmt.Errorf("只有图片有缩略图")
	}
	thumbPath := materialThumbPath(a)
	if obj, err := storage.Attachments.Open(thumbPath); err == nil {
		return obj, nil
	}
	data, err := makeMaterialThumbnail(a)
	if err != nil {
		return nil, err
	}
	if _, err := storage.Attachments.Save(thumbPath, bytes.NewReader(data), int64(len(data))); err != nil {
		return nil, err
	}
	return storage.Attachments.Open(thumbPath)
}

func makeMaterialThumbnail(a *odm_model.MaterialAttachment) ([]byte, error) {
	src, err := storage.Attachments.Open(a.RelativePath())
	if err != nil {
		return nil, err
	}
	defer src.Close()
	cfg, _, err := image.DecodeConfig(src)
	if err != nil {
		return nil, fmt.Errorf("无法读取图片: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > materialThumbMaxPixels {
		return nil, fmt.Errorf("图片尺寸过大，无法生成缩略图")
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(src)
	if err != nil {
		return nil, fmt.Errorf("无法读取图片: %w", err)
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w > materialThumbMaxSide || h > materialThumbMaxSide {
		if w >= h {
			h = max(1, h*materialThumbMaxSide/w)
			w = materialThumbMaxSide
		} else {
			w = max(1, w*materialThumbMaxSide/h)
			h = materialThumbMaxSide
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, draw.Over, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
