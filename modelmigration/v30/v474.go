// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type leadMailSourceV474 struct {
	ID           int64     `xorm:"pk autoincr"`
	LeadID       int64     `xorm:"NOT NULL INDEX UNIQUE(lead_token)"`
	MessageID    int64     `xorm:"NOT NULL INDEX"`
	FollowupID   int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ContentKind  string    `xorm:"VARCHAR(20) NOT NULL DEFAULT ''"`
	RequestToken string    `xorm:"VARCHAR(36) NOT NULL UNIQUE(lead_token)"`
	CreatedBy    int64     `xorm:"NOT NULL"`
	CreatedAt    time.Time `xorm:"created"`
}

func (leadMailSourceV474) TableName() string { return "odm_lead_mail_source" }

// leadAttachmentV474 has its own private copy. Access never uses the source
// mailbox attachment URL or the permissions of the account that captured it.
type leadAttachmentV474 struct {
	ID                 int64     `xorm:"pk autoincr"`
	LeadID             int64     `xorm:"NOT NULL INDEX UNIQUE(lead_attachment)"`
	MailSourceID       int64     `xorm:"NOT NULL INDEX"`
	SourceAttachmentID int64     `xorm:"NOT NULL UNIQUE(lead_attachment)"`
	UUID               string    `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	Name               string    `xorm:"VARCHAR(255) NOT NULL"`
	Size               int64     `xorm:"NOT NULL"`
	CreatedAt          time.Time `xorm:"created"`
}

func (leadAttachmentV474) TableName() string { return "odm_lead_attachment" }

func AddODMLeadMailSources(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(leadMailSourceV474), new(leadAttachmentV474))
	return err
}
