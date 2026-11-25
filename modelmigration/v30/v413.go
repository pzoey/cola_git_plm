// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// approvalInstanceV413 stores one submission of one business record. unique_key
// makes a repeated submit idempotent, and the approver snapshot freezes the
// resolved approvers at submit time.
type approvalInstanceV413 struct {
	ID int64 `xorm:"pk autoincr"`

	BusinessType  string `xorm:"VARCHAR(100) NOT NULL INDEX"`
	BusinessID    int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	BusinessTitle string `xorm:"VARCHAR(255)"`

	DefinitionID      int64  `xorm:"NOT NULL DEFAULT 0"`
	DefinitionVersion int    `xorm:"NOT NULL DEFAULT 0"`
	ApproverSnapshot  string `xorm:"TEXT"`

	Status      string `xorm:"VARCHAR(20) NOT NULL INDEX"`
	CurrentStep int    `xorm:"NOT NULL DEFAULT 1"`

	UniqueKey        string `xorm:"VARCHAR(200) NOT NULL DEFAULT '' UNIQUE"`
	ParentInstanceID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`

	InitiatedBy   int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	TraceID       string `xorm:"VARCHAR(64)"`
	ExecutionNote string `xorm:"VARCHAR(1000)"`

	ExecutionStatus string     `xorm:"VARCHAR(20) NOT NULL DEFAULT 'pending'"`
	ExecutionError  string     `xorm:"TEXT"`
	DecidedAt       *time.Time `xorm:"index"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (approvalInstanceV413) TableName() string { return "odm_approval_instance" }

func AddODMApprovalInstance(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(approvalInstanceV413),
	); err != nil {
		return fmt.Errorf("同步审批实例表失败: %w", err)
	}
	return nil
}
