// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"gitea.dev/modelmigration/base"
	"time"
	"xorm.io/xorm"
)

type requirementV389 struct {
	ID                int64  `xorm:"pk autoincr"`
	DescriptionFormat string `xorm:"VARCHAR(16) NOT NULL DEFAULT 'plain'"`
}

func (requirementV389) TableName() string { return "odm_project_requirement" }

type requirementAttachmentV389 struct {
	ID            int64     `xorm:"pk autoincr"`
	RequirementID int64     `xorm:"NOT NULL INDEX"`
	UUID          string    `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	Name          string    `xorm:"VARCHAR(255) NOT NULL"`
	Size          int64     `xorm:"NOT NULL"`
	UploaderID    int64     `xorm:"NOT NULL INDEX"`
	CreatedAt     time.Time `xorm:"created"`
}

func (requirementAttachmentV389) TableName() string { return "odm_requirement_attachment" }

func AddODMRequirementContent(_ context.Context, x base.EngineMigration) error {
	// Historical descriptions keep their bytes and render as plain text. Re-running
	// the migration never rewrites rich text saved after the first run.
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(requirementV389), new(requirementAttachmentV389))
	return err
}
