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

// RequirementAttachment uses the configured Gitea attachment object storage,
// without inventing a repository for an independent business requirement.
type RequirementAttachment struct {
	ID            int64     `xorm:"pk autoincr"`
	RequirementID int64     `xorm:"'work_item_id' NOT NULL INDEX"`
	UUID          string    `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	Name          string    `xorm:"VARCHAR(255) NOT NULL"`
	Size          int64     `xorm:"NOT NULL"`
	UploaderID    int64     `xorm:"NOT NULL INDEX"`
	CreatedAt     time.Time `xorm:"created"`
	UploaderName  string    `xorm:"-"`
}

func (RequirementAttachment) TableName() string { return "odm_work_item_attachment" }
func (a *RequirementAttachment) RelativePath() string {
	return repo_model.AttachmentRelativePath(a.UUID)
}

func init() { db.RegisterModel(new(RequirementAttachment)) }

func ListRequirementAttachments(ctx context.Context, requirementID int64) ([]*RequirementAttachment, error) {
	items := make([]*RequirementAttachment, 0)
	err := db.GetEngine(ctx).Where("work_item_id = ?", requirementID).Asc("id").Find(&items)
	return items, err
}

func GetRequirementAttachment(ctx context.Context, requirementID, attachmentID int64) (*RequirementAttachment, error) {
	item := new(RequirementAttachment)
	has, err := db.GetEngine(ctx).Where("id = ? AND work_item_id = ?", attachmentID, requirementID).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("需求附件不存在")
	}
	return item, nil
}
