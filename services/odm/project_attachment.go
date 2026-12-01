// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"path"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	"gitea.dev/services/context/upload"

	"github.com/google/uuid"
)

// ProjectAttachmentView is a unified row in the project attachment list.
type ProjectAttachmentView struct {
	ID               int64
	Name             string
	FileType         string
	Source           string // project, requirement
	SourceLabel      string
	RequirementID    int64
	RequirementTitle string
	UploaderName     string
	CreatedAtText    string
	DownloadURL      string
	PreviewURL       string
	Size             int64
}

func attachmentFileType(name string) string {
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
	if ext == "" {
		return "未知"
	}
	return ext
}

func cleanupProjectAttachmentObjects(items []*odm_model.ProjectAttachment) {
	for _, item := range items {
		if item == nil || item.UUID == "" || storage.Attachments == nil {
			continue
		}
		if err := storage.Attachments.Delete(item.RelativePath()); err != nil {
			log.Error("Clean project attachment object %s: %v", item.UUID, err)
		}
	}
}

func storeProjectFile(file *multipart.FileHeader, attachment *odm_model.ProjectAttachment) error {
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

func validateUploadHeaders(files []*multipart.FileHeader) error {
	if len(files) == 0 {
		return fmt.Errorf("请选择要上传的文件")
	}
	if storage.Attachments == nil {
		return fmt.Errorf("附件存储尚未初始化")
	}
	if !setting.Attachment.Enabled {
		return fmt.Errorf("系统已关闭附件上传")
	}
	if len(files) > setting.Attachment.MaxFiles {
		return fmt.Errorf("附件数量超过系统限制")
	}
	for _, file := range files {
		if file == nil || file.Size < 0 || file.Filename == "" || file.Filename == "." || file.Filename == ".." || !utf8.ValidString(file.Filename) || path.Base(file.Filename) != file.Filename || strings.ContainsAny(file.Filename, "\\/\r\n\x00") || len(file.Filename) > 255 {
			return fmt.Errorf("附件名称或大小无效")
		}
		if setting.Attachment.MaxSize >= 0 && file.Size > setting.Attachment.MaxSize<<20 {
			return fmt.Errorf("附件 %s 超过大小限制", file.Filename)
		}
	}
	return nil
}

// SaveProjectAttachments stores project-level files with the requirement attachment storage scheme.
func SaveProjectAttachments(ctx context.Context, doer *user_model.User, projectID int64, files []*multipart.FileHeader) error {
	if doer == nil || doer.ID <= 0 {
		return fmt.Errorf("请先登录")
	}
	if err := EnsureCanReadProject(ctx, doer, projectID); err != nil {
		return err
	}
	if err := validateUploadHeaders(files); err != nil {
		return err
	}
	var added []*odm_model.ProjectAttachment
	err := db.WithTx(ctx, func(tx context.Context) error {
		existing, err := odm_model.ListProjectAttachments(tx, projectID)
		if err != nil {
			return err
		}
		if len(existing)+len(files) > setting.Attachment.MaxFiles {
			return fmt.Errorf("附件总数超过系统限制，请先移除部分附件")
		}
		for _, file := range files {
			attachment := &odm_model.ProjectAttachment{
				ProjectID:  projectID,
				UUID:       uuid.New().String(),
				Name:       file.Filename,
				UploaderID: doer.ID,
			}
			added = append(added, attachment)
			if err := storeProjectFile(file, attachment); err != nil {
				return err
			}
			if err := odm_model.InsertProjectAttachment(tx, attachment); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		cleanupProjectAttachmentObjects(added)
		return err
	}
	return nil
}

func GetReadableProjectAttachment(ctx context.Context, doer *user_model.User, projectID, attachmentID int64) (*odm_model.ProjectAttachment, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("请先登录")
	}
	if err := EnsureCanReadProject(ctx, doer, projectID); err != nil {
		return nil, err
	}
	return odm_model.GetProjectAttachment(ctx, projectID, attachmentID)
}

func CountProjectAttachmentViews(ctx context.Context, projectID int64) (int64, error) {
	projectCount, err := odm_model.CountProjectAttachments(ctx, projectID)
	if err != nil {
		return 0, err
	}
	requirementCount, err := odm_model.CountRequirementAttachmentsByProjectID(ctx, projectID)
	if err != nil {
		return 0, err
	}
	return projectCount + requirementCount, nil
}

func ListProjectAttachmentViewsPaged(ctx context.Context, doer *user_model.User, projectID int64, page, pageSize int) ([]*ProjectAttachmentView, int64, error) {
	views, err := ListProjectAttachmentViews(ctx, doer, projectID)
	if err != nil {
		return nil, 0, err
	}
	total := int64(len(views))
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	start := (page - 1) * pageSize
	if start >= len(views) {
		return []*ProjectAttachmentView{}, total, nil
	}
	end := start + pageSize
	if end > len(views) {
		end = len(views)
	}
	return views[start:end], total, nil
}

func ListProjectAttachmentViews(ctx context.Context, doer *user_model.User, projectID int64) ([]*ProjectAttachmentView, error) {
	projectFiles, err := odm_model.ListProjectAttachments(ctx, projectID)
	if err != nil {
		return nil, err
	}
	requirementScope, err := DataScopeCond(ctx, doer, "requirement")
	if err != nil {
		return nil, err
	}
	requirements, _, err := odm_model.ListProjectRequirements(ctx, odm_model.RequirementListOptions{ProjectID: projectID, Scope: requirementScope, Page: 1, PageSize: 1000})
	if err != nil {
		return nil, err
	}
	reqIDs := make([]int64, 0, len(requirements))
	reqMap := map[int64]*odm_model.ProjectRequirement{}
	for _, item := range requirements {
		reqIDs = append(reqIDs, item.ID)
		reqMap[item.ID] = item
	}
	reqFiles, err := odm_model.ListRequirementAttachmentsByRequirementIDs(ctx, reqIDs)
	if err != nil {
		return nil, err
	}

	views := make([]*ProjectAttachmentView, 0)
	for _, item := range projectFiles {
		views = append(views, &ProjectAttachmentView{
			ID:            item.ID,
			Name:          item.Name,
			FileType:      attachmentFileType(item.Name),
			Source:        "project",
			SourceLabel:   "机会点",
			UploaderName:  resolveUserDisplayName(ctx, item.UploaderID),
			CreatedAtText: item.CreatedAt.Format("2006-01-02 15:04"),
			Size:          item.Size,
		})
	}
	for requirementID, files := range reqFiles {
		requirement := reqMap[requirementID]
		title := fmt.Sprintf("工作事项 #%d", requirementID)
		if requirement != nil {
			title = requirement.Title
		}
		for _, item := range files {
			views = append(views, &ProjectAttachmentView{
				ID:               item.ID,
				Name:             item.Name,
				FileType:         attachmentFileType(item.Name),
				Source:           "requirement",
				SourceLabel:      "需求",
				RequirementID:    requirementID,
				RequirementTitle: title,
				UploaderName:     resolveUserDisplayName(ctx, item.UploaderID),
				CreatedAtText:    item.CreatedAt.Format("2006-01-02 15:04"),
				Size:             item.Size,
			})
		}
	}
	// Stable display: project files first (upload order), then requirement files by requirement then id.
	return views, nil
}
