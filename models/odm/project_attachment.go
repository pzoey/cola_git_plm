// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
	repo_model "gitea.dev/models/repo"
)

// ProjectAttachment uses the configured Gitea attachment object storage,
// the same path scheme as requirement attachments, without inventing a repository.
type ProjectAttachment struct {
	ID           int64     `xorm:"pk autoincr"`
	ProjectID    int64     `xorm:"NOT NULL INDEX"`
	UUID         string    `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	Name         string    `xorm:"VARCHAR(255) NOT NULL"`
	Size         int64     `xorm:"NOT NULL"`
	UploaderID   int64     `xorm:"NOT NULL INDEX"`
	CreatedAt    time.Time `xorm:"created"`
	UploaderName string    `xorm:"-"`
}

func (ProjectAttachment) TableName() string { return "odm_project_attachment" }

func (a *ProjectAttachment) RelativePath() string {
	return repo_model.AttachmentRelativePath(a.UUID)
}

func init() { db.RegisterModel(new(ProjectAttachment)) }

func CountProjectAttachments(ctx context.Context, projectID int64) (int64, error) {
	total, err := db.GetEngine(ctx).Where("project_id = ?", projectID).Count(new(ProjectAttachment))
	if err != nil {
		return 0, fmt.Errorf("统计机会点附件失败: %w", err)
	}
	return total, nil
}

func CountRequirementAttachmentsByProjectID(ctx context.Context, projectID int64) (int64, error) {
	total, err := db.GetEngine(ctx).
		Where("requirement_id IN (SELECT id FROM odm_project_requirement WHERE project_id = ?)", projectID).
		Count(new(RequirementAttachment))
	if err != nil {
		return 0, fmt.Errorf("统计关联需求附件失败: %w", err)
	}
	return total, nil
}

func ListProjectAttachments(ctx context.Context, projectID int64) ([]*ProjectAttachment, error) {
	items := make([]*ProjectAttachment, 0)
	err := db.GetEngine(ctx).Where("project_id = ?", projectID).Asc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询机会点附件失败: %w", err)
	}
	return items, nil
}

func GetProjectAttachment(ctx context.Context, projectID, attachmentID int64) (*ProjectAttachment, error) {
	item := new(ProjectAttachment)
	has, err := db.GetEngine(ctx).Where("id = ? AND project_id = ?", attachmentID, projectID).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("机会点附件不存在")
	}
	return item, nil
}

func InsertProjectAttachment(ctx context.Context, item *ProjectAttachment) error {
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("保存机会点附件失败: %w", err)
	}
	return nil
}

// ListRequirementAttachmentsByRequirementIDs returns attachments for many requirements, keyed by requirement ID.
func ListRequirementAttachmentsByRequirementIDs(ctx context.Context, requirementIDs []int64) (map[int64][]*RequirementAttachment, error) {
	result := make(map[int64][]*RequirementAttachment)
	if len(requirementIDs) == 0 {
		return result, nil
	}
	items := make([]*RequirementAttachment, 0)
	err := db.GetEngine(ctx).In("requirement_id", requirementIDs).Asc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询需求附件失败: %w", err)
	}
	for _, item := range items {
		result[item.RequirementID] = append(result[item.RequirementID], item)
	}
	return result, nil
}
