// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path"
	"strings"
	"unicode/utf8"
	"uuid"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	"gitea.dev/services/context/upload"
)

func cleanupRequirementObjects(items []*odm_model.RequirementAttachment) {
	for _, item := range items {
		if err := storage.Attachments.Delete(item.RelativePath()); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Error("Clean requirement attachment object %s: %v", item.UUID, err)
		}
	}
}

// SaveRequirementContent commits the requirement and all attachment metadata in
// one transaction. Files are only stored on submit, so abandoned forms leave no
// server-side pending uploads. New objects are removed if any write fails.
func SaveRequirementContent(ctx context.Context, doer *user_model.User, id int64, input RequirementInput, files []*multipart.FileHeader, removeIDs []int64) (*odm_model.ProjectRequirement, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("请先登录")
	}
	if len(files) > 0 && storage.Attachments == nil {
		return nil, fmt.Errorf("附件存储尚未初始化")
	}
	if len(files) > 0 && !setting.Attachment.Enabled {
		return nil, fmt.Errorf("系统已关闭附件上传")
	}
	if len(files) > 0 && len(files) > setting.Attachment.MaxFiles {
		return nil, fmt.Errorf("附件数量超过系统限制")
	}
	for _, file := range files {
		if file == nil || file.Size < 0 || file.Filename == "" || file.Filename == "." || file.Filename == ".." || !utf8.ValidString(file.Filename) || path.Base(file.Filename) != file.Filename || strings.ContainsAny(file.Filename, "\\/\r\n\x00") || len(file.Filename) > 255 {
			return nil, fmt.Errorf("附件名称或大小无效")
		}
		if setting.Attachment.MaxSize >= 0 && file.Size > setting.Attachment.MaxSize<<20 {
			return nil, fmt.Errorf("附件 %s 超过大小限制", file.Filename)
		}
	}
	var item *odm_model.ProjectRequirement
	var added, removed []*odm_model.RequirementAttachment
	err := db.WithTx(ctx, func(tx context.Context) error {
		if id > 0 {
			// Serialize attachment count, removal, ownership and content updates on the
			// requirement row. This also prevents concurrent edits exceeding MaxFiles.
			if _, err := db.GetEngine(tx).Exec("UPDATE odm_project_requirement SET title = title WHERE id = ?", id); err != nil {
				return err
			}
			var err error
			item, err = odm_model.GetProjectRequirementByID(tx, id)
			if err != nil {
				return err
			}
			if err := EnsureCanReadRequirement(tx, doer, item); err != nil {
				return err
			}
		} else {
			if len(removeIDs) != 0 {
				return fmt.Errorf("新需求没有可移除的已保存附件")
			}
			input.CreatedBy = doer.ID
			if input.ProjectID > 0 {
				if err := EnsureCanReadProject(tx, doer, input.ProjectID); err != nil {
					return err
				}
			}
			if input.ProductVersionID > 0 {
				if err := EnsureUserCanReadProductVersion(tx, doer, input.ProductVersionID); err != nil {
					return err
				}
			}
		}
		existing := make([]*odm_model.RequirementAttachment, 0)
		if id > 0 {
			var err error
			existing, err = odm_model.ListRequirementAttachments(tx, id)
			if err != nil {
				return err
			}
		}
		requested := make(map[int64]bool, len(removeIDs))
		for _, removeID := range removeIDs {
			if removeID <= 0 || requested[removeID] {
				return fmt.Errorf("附件移除参数无效")
			}
			requested[removeID] = true
		}
		for _, attachment := range existing {
			if requested[attachment.ID] {
				removed = append(removed, attachment)
				delete(requested, attachment.ID)
			}
		}
		if len(requested) != 0 {
			return fmt.Errorf("附件不属于当前需求或已被移除，请刷新页面")
		}
		// Existing attachments remain readable when uploads are disabled or a new
		// lower limit is configured. The limit applies whenever new files are added.
		if len(files) > 0 && len(existing)-len(removed)+len(files) > setting.Attachment.MaxFiles {
			return fmt.Errorf("附件总数超过系统限制，请先移除部分附件")
		}
		if id > 0 {
			if err := UpdateRequirement(tx, doer, id, input); err != nil {
				return err
			}
			var err error
			item, err = odm_model.GetProjectRequirementByID(tx, id)
			if err != nil {
				return err
			}
		} else {
			var err error
			item, err = CreateRequirement(tx, input)
			if err != nil {
				return err
			}
		}
		for _, file := range files {
			attachment := &odm_model.RequirementAttachment{RequirementID: item.ID, UUID: uuid.New().String(), Name: file.Filename, UploaderID: doer.ID}
			// Include even a partially written object in rollback cleanup.
			added = append(added, attachment)
			if err := storeRequirementFile(file, attachment); err != nil {
				return err
			}
			if _, err := db.GetEngine(tx).Insert(attachment); err != nil {
				return err
			}
		}
		for _, attachment := range removed {
			if _, err := db.GetEngine(tx).ID(attachment.ID).Where("requirement_id = ?", item.ID).Delete(new(odm_model.RequirementAttachment)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		cleanupRequirementObjects(added)
		return nil, err
	}
	// Delete old bytes only after commit; a rollback must keep old attachments.
	cleanupRequirementObjects(removed)
	// Requirement events written in this transaction are committed now.
	KickBusinessEventDispatch()
	return item, nil
}

func storeRequirementFile(file *multipart.FileHeader, attachment *odm_model.RequirementAttachment) error {
	reader, err := file.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	buf := make([]byte, 1024)
	n, err := io.ReadFull(reader, buf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return err
	}
	buf = buf[:n]
	if err := upload.Verify(buf, attachment.Name, setting.Attachment.AllowedTypes); err != nil {
		return fmt.Errorf("附件 %s 的类型不允许上传：%w", attachment.Name, err)
	}
	// Multipart computes Size from the received bytes, not a client size field.
	size, err := storage.Attachments.Save(attachment.RelativePath(), io.MultiReader(bytes.NewReader(buf), reader), file.Size)
	if err != nil {
		return fmt.Errorf("保存附件 %s 失败：%w", attachment.Name, err)
	}
	if size != file.Size {
		return fmt.Errorf("附件 %s 保存不完整", attachment.Name)
	}
	attachment.Size = size
	return nil
}

// Both IDs and current requirement access are verified on every download.
func GetReadableRequirementAttachment(ctx context.Context, doer *user_model.User, requirementID, attachmentID int64) (*odm_model.RequirementAttachment, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("请先登录")
	}
	item, err := odm_model.GetProjectRequirementByID(ctx, requirementID)
	if err != nil {
		return nil, err
	}
	if err := EnsureCanReadRequirement(ctx, doer, item); err != nil {
		return nil, err
	}
	return odm_model.GetRequirementAttachment(ctx, requirementID, attachmentID)
}

func RequirementAttachmentsForDisplay(ctx context.Context, requirementID int64) ([]*odm_model.RequirementAttachment, error) {
	items, err := odm_model.ListRequirementAttachments(ctx, requirementID)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		item.UploaderName = fmt.Sprintf("用户 #%d", item.UploaderID)
		if user, err := user_model.GetUserByID(ctx, item.UploaderID); err == nil {
			item.UploaderName = user.Name
			if strings.TrimSpace(user.FullName) != "" {
				item.UploaderName = user.FullName
			}
		}
	}
	return items, nil
}
