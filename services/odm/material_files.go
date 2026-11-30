package odm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	"gitea.dev/modules/typesniffer"
	"gitea.dev/services/context/upload"
	"github.com/google/uuid"
)

// Materials are shared signed-in master data, matching the existing library.
// Disabled records remain restricted to system maintenance.
func EnsureMaterialAccess(ctx context.Context, doer *user_model.User, id int64) (*odm_model.Material, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("请先登录")
	}
	material, err := GetMaterialForUser(ctx, doer, id)
	if err != nil {
		return nil, err
	}
	if material.Status != "enabled" && !doer.IsAdmin {
		return nil, fmt.Errorf("无权访问停用物料")
	}
	return material, nil
}

func cleanupMaterialFiles(items []*odm_model.MaterialAttachment) {
	for _, a := range items {
		if err := storage.Attachments.Delete(a.RelativePath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Error("清理物料附件 %s: %v", a.UUID, err)
		}
		// T21: an album image may carry a cached thumbnail next to it.
		if a.Kind == odm_model.MaterialMediaImage {
			if err := storage.Attachments.Delete(materialThumbPath(a)); err != nil && !errors.Is(err, os.ErrNotExist) {
				log.Error("清理物料缩略图 %s: %v", a.UUID, err)
			}
		}
	}
}

// Files use the configured attachment driver and limits. On failure all newly
// written objects, including partially written files, are removed.
func storeMaterialFiles(files []*multipart.FileHeader, doerID int64, image bool) ([]*odm_model.MaterialAttachment, error) {
	kind := odm_model.MaterialMediaFile
	if image {
		kind = odm_model.MaterialMediaImage
	}
	return storeMaterialFilesOfKind(files, doerID, kind)
}

// storeMaterialFilesOfKind stores files as images, MP4 videos or plain files.
func storeMaterialFilesOfKind(files []*multipart.FileHeader, doerID int64, kind string) ([]*odm_model.MaterialAttachment, error) {
	items := make([]*odm_model.MaterialAttachment, 0, len(files))
	success := false
	defer func() {
		if !success {
			cleanupMaterialFiles(items)
		}
	}()
	if len(files) > 0 && (!setting.Attachment.Enabled || storage.Attachments == nil) {
		return nil, fmt.Errorf("附件上传不可用")
	}
	if len(files) > setting.Attachment.MaxFiles {
		return nil, fmt.Errorf("附件数量超过系统限制")
	}
	for _, header := range files {
		if header == nil || header.Size < 0 || header.Filename == "" || header.Filename == "." || header.Filename == ".." || !utf8.ValidString(header.Filename) || path.Base(header.Filename) != header.Filename || strings.ContainsAny(header.Filename, "\\/\r\n\x00") || len(header.Filename) > 255 {
			return nil, fmt.Errorf("附件名称或大小无效")
		}
		if setting.Attachment.MaxSize >= 0 && header.Size > setting.Attachment.MaxSize<<20 {
			return nil, fmt.Errorf("附件超过大小限制")
		}
		source, err := header.Open()
		if err != nil {
			return nil, err
		}
		head := make([]byte, 512)
		n, readErr := io.ReadFull(source, head)
		if readErr != nil && readErr != io.EOF && readErr != io.ErrUnexpectedEOF {
			source.Close()
			return nil, readErr
		}
		head = head[:n]
		if err = upload.Verify(head, header.Filename, setting.Attachment.AllowedTypes); err != nil {
			source.Close()
			return nil, err
		}
		mime := typesniffer.DetectContentType(head).GetMimeType()
		if kind == odm_model.MaterialMediaImage && mime != "image/png" && mime != "image/jpeg" && mime != "image/gif" && mime != "image/webp" {
			source.Close()
			return nil, fmt.Errorf("图片仅支持 PNG、JPEG、GIF、WebP")
		}
		if kind == odm_model.MaterialMediaVideo && (mime != "video/mp4" || strings.ToLower(path.Ext(header.Filename)) != ".mp4") {
			source.Close()
			return nil, fmt.Errorf("视频仅支持 MP4")
		}
		a := &odm_model.MaterialAttachment{UUID: uuid.NewString(), Name: header.Filename, Size: header.Size, UploaderID: doerID, MIME: mime, Kind: kind}
		items = append(items, a)
		digest := sha256.New()
		reader := io.TeeReader(io.MultiReader(bytes.NewReader(head), source), digest)
		written, saveErr := storage.Attachments.Save(a.RelativePath(), io.LimitReader(reader, header.Size+1), header.Size)
		source.Close()
		if saveErr != nil {
			return nil, saveErr
		}
		if written != header.Size {
			return nil, fmt.Errorf("附件实际大小不一致")
		}
		a.SHA256 = hex.EncodeToString(digest.Sum(nil))
	}
	success = true
	return items, nil
}
func storeMaterialUploadGroups(images, files []*multipart.FileHeader, doerID int64) ([]*odm_model.MaterialAttachment, error) {
	if len(images)+len(files) > setting.Attachment.MaxFiles {
		return nil, fmt.Errorf("图片与附件总数超过系统限制")
	}
	a, err := storeMaterialFiles(images, doerID, true)
	if err != nil {
		return nil, err
	}
	b, err := storeMaterialFiles(files, doerID, false)
	if err != nil {
		cleanupMaterialFiles(a)
		return nil, err
	}
	return append(a, b...), nil
}
func SaveMaterialRecord(ctx context.Context, doer *user_model.User, id int64, input MaterialInput, images, files []*multipart.FileHeader, removeIDs []int64) (*odm_model.Material, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("请先登录")
	}
	input.CreatedBy = doer.ID
	added, err := storeMaterialUploadGroups(images, files, doer.ID)
	if err != nil {
		return nil, err
	}
	var removed []*odm_model.MaterialAttachment
	var material *odm_model.Material
	err = db.WithTx(ctx, func(tx context.Context) error {
		if id > 0 {
			if err := lockInquiryMaterial(tx, id); err != nil {
				return err
			}
			if _, err := EnsureMaterialAccess(tx, doer, id); err != nil {
				return err
			}
			if err := UpdateMaterial(tx, id, input); err != nil {
				return err
			}
			var err error
			material, err = GetMaterial(tx, id)
			if err != nil {
				return err
			}
		} else {
			if len(removeIDs) > 0 {
				return fmt.Errorf("新物料无已保存附件")
			}
			var err error
			material, err = createMaterialRecord(tx, input, nil)
			if err != nil {
				return err
			}
		}
		seen := make(map[int64]bool)
		for _, removeID := range removeIDs {
			if removeID <= 0 || seen[removeID] {
				return fmt.Errorf("移除附件参数无效")
			}
			seen[removeID] = true
			a := new(odm_model.MaterialAttachment)
			has, err := db.GetEngine(tx).Where("id = ? AND material_id = ? AND inquiry_id = 0 AND quote_id = 0", removeID, material.ID).Get(a)
			if err != nil {
				return err
			}
			if !has {
				return fmt.Errorf("附件不属于当前物料")
			}
			if _, err = db.GetEngine(tx).ID(a.ID).Delete(new(odm_model.MaterialAttachment)); err != nil {
				return err
			}
			// T21: removing the chosen cover falls back to the first image.
			if material.CoverAttachmentID == a.ID {
				if err := setMaterialCoverColumn(tx, material.ID, 0); err != nil {
					return err
				}
				material.CoverAttachmentID = 0
			}
			removed = append(removed, a)
		}
		existing, err := ListMaterialFiles(tx, material.ID, 0, 0)
		if err != nil {
			return err
		}
		// T21: album media (images and videos) have their own limit; the
		// attachment limit counts plain files only.
		existingAlbum, existingFiles := countMaterialMediaKinds(existing)
		addedAlbum, addedFiles := countMaterialMediaKinds(added)
		if addedFiles > 0 && existingFiles+addedFiles > setting.Attachment.MaxFiles {
			return fmt.Errorf("物料附件总数超过系统限制")
		}
		if addedAlbum > 0 && existingAlbum+addedAlbum > MaterialAlbumMaxItems {
			return fmt.Errorf("物料相册最多 %d 个图片或视频", MaterialAlbumMaxItems)
		}
		for _, a := range added {
			a.MaterialID = material.ID
			if _, err = db.GetEngine(tx).Insert(a); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		cleanupMaterialFiles(added)
		return nil, err
	}
	cleanupMaterialFiles(removed)
	return material, nil
}
func GetReadableMaterialFile(ctx context.Context, doer *user_model.User, id int64) (*odm_model.MaterialAttachment, error) {
	a := new(odm_model.MaterialAttachment)
	ok, err := db.GetEngine(ctx).ID(id).Get(a)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("附件不存在")
	}
	if a.MaterialID > 0 {
		if _, err := EnsureMaterialAccess(ctx, doer, a.MaterialID); err != nil {
			return nil, err
		}
	} else {
		w := new(odm_model.CommitWorkspace)
		ok, err := db.GetEngine(ctx).ID(a.WorkspaceID).Get(w)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("工作区不存在")
		}
		if err := EnsureUserCanReadProductVersion(ctx, doer, w.ProductVersionID); err != nil {
			return nil, err
		}
	}
	return a, nil
}
