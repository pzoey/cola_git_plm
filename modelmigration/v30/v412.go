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

// approvalDefinitionV412 stores one version of a create approval flow. code and
// version are unique together so a flow edit appends a version instead of
// rewriting the flow a historical instance was submitted with.
type approvalDefinitionV412 struct {
	ID int64 `xorm:"pk autoincr"`

	Code               string `xorm:"VARCHAR(100) NOT NULL UNIQUE(approval_definition_version)"`
	BusinessObjectCode string `xorm:"VARCHAR(100) NOT NULL DEFAULT '' INDEX"`

	Name           string `xorm:"VARCHAR(255) NOT NULL"`
	Description    string `xorm:"VARCHAR(1000)"`
	DefinitionJSON string `xorm:"TEXT"`
	Version        int    `xorm:"NOT NULL DEFAULT 1 UNIQUE(approval_definition_version)"`
	Enabled        bool   `xorm:"NOT NULL DEFAULT true INDEX"`

	CreatedBy int64 `xorm:"NOT NULL DEFAULT 0"`
	UpdatedBy int64 `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (approvalDefinitionV412) TableName() string { return "odm_approval_definition" }

func AddODMApprovalDefinition(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(approvalDefinitionV412),
	); err != nil {
		return fmt.Errorf("同步审批流程表失败: %w", err)
	}
	return nil
}
