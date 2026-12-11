// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type leadDraftV484 struct {
	ID          int64     `xorm:"pk autoincr"`
	ProjectID   int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CreatedBy   int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Title       string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	PayloadJSON string    `xorm:"LONGTEXT"`
	Version     int       `xorm:"NOT NULL DEFAULT 0"`
	LeadID      int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Status      string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'draft' INDEX"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (leadDraftV484) TableName() string { return "odm_lead_draft" }

// AddODMLeadDrafts adds the private drafts of the T34 lead creation page. A
// draft keeps the three steps and the initial work items as JSON until the
// applicant submits it for lead review.
func AddODMLeadDrafts(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(leadDraftV484))
	return err
}
