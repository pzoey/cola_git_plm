// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"time"

	"gitea.dev/models/db"
	repo_model "gitea.dev/models/repo"
)

const (
	LeadMailExcerpt   = "excerpt"
	LeadMailNote      = "note"
	LeadMailAIExtract = "ai_extract"
)

// LeadMailSource is provenance for one confirmed capture, not a second note.
type LeadMailSource struct {
	ID           int64     `xorm:"pk autoincr"`
	LeadID       int64     `xorm:"NOT NULL INDEX UNIQUE(lead_token)"`
	MessageID    int64     `xorm:"NOT NULL INDEX"`
	FollowupID   int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ContentKind  string    `xorm:"VARCHAR(20) NOT NULL DEFAULT ''"`
	RequestToken string    `xorm:"VARCHAR(36) NOT NULL UNIQUE(lead_token)"`
	CreatedBy    int64     `xorm:"NOT NULL"`
	CreatedAt    time.Time `xorm:"created"`
}

func (LeadMailSource) TableName() string { return "odm_lead_mail_source" }

// LeadAttachment has its own private copy. Access never uses the source
// mailbox attachment URL or the permissions of the account that captured it.
type LeadAttachment struct {
	ID                 int64     `xorm:"pk autoincr"`
	LeadID             int64     `xorm:"NOT NULL INDEX UNIQUE(lead_attachment)"`
	MailSourceID       int64     `xorm:"NOT NULL INDEX"`
	SourceAttachmentID int64     `xorm:"NOT NULL UNIQUE(lead_attachment)"`
	UUID               string    `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	Name               string    `xorm:"VARCHAR(255) NOT NULL"`
	Size               int64     `xorm:"NOT NULL"`
	CreatedAt          time.Time `xorm:"created"`
}

func (LeadAttachment) TableName() string      { return "odm_lead_attachment" }
func (a LeadAttachment) RelativePath() string { return repo_model.AttachmentRelativePath(a.UUID) }

func init() {
	db.RegisterModel(new(LeadMailSource))
	db.RegisterModel(new(LeadAttachment))
}

func LeadMailFollowupKinds(ctx context.Context, leadID int64, notes []*LeadFollowup) (map[int64]string, error) {
	kinds := make(map[int64]string, len(notes))
	if len(notes) == 0 {
		return kinds, nil
	}
	ids := make([]int64, 0, len(notes))
	for _, note := range notes {
		ids = append(ids, note.ID)
	}
	var sources []*LeadMailSource
	if err := db.GetEngine(ctx).Where("lead_id = ?", leadID).In("followup_id", ids).
		Cols("followup_id", "content_kind").Find(&sources); err != nil {
		return nil, err
	}
	for _, source := range sources {
		kinds[source.FollowupID] = source.ContentKind
	}
	return kinds, nil
}

func ListLeadAttachments(ctx context.Context, leadID int64, page, pageSize int) ([]*LeadAttachment, int64, error) {
	attachments := make([]*LeadAttachment, 0)
	total, err := db.GetEngine(ctx).Where("lead_id = ?", leadID).Count(new(LeadAttachment))
	if err != nil {
		return nil, 0, err
	}
	err = db.GetEngine(ctx).Where("lead_id = ?", leadID).Desc("id").
		Limit(pageSize, (page-1)*pageSize).Find(&attachments)
	return attachments, total, err
}
