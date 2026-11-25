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

// approvalTaskV414 stores one assignee decision inside one step. The unique key
// (instance_id, step_index, assignee_id) keeps one person from being asked twice
// for the same step.
type approvalTaskV414 struct {
	ID int64 `xorm:"pk autoincr"`

	InstanceID int64  `xorm:"NOT NULL DEFAULT 0 UNIQUE(approval_task_step) INDEX"`
	StepIndex  int    `xorm:"NOT NULL DEFAULT 1 UNIQUE(approval_task_step)"`
	StepName   string `xorm:"VARCHAR(255)"`

	AssigneeID   int64  `xorm:"NOT NULL DEFAULT 0 UNIQUE(approval_task_step) INDEX"`
	AssigneeName string `xorm:"VARCHAR(255)"`

	Status    string `xorm:"VARCHAR(20) NOT NULL INDEX"`
	Comment   string `xorm:"VARCHAR(2000)"`
	DecidedAt *time.Time

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (approvalTaskV414) TableName() string { return "odm_approval_task" }

func AddODMApprovalTask(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(approvalTaskV414),
	); err != nil {
		return fmt.Errorf("同步审批任务表失败: %w", err)
	}
	return nil
}
