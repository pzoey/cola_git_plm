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

// approvalRecordV415 is the append-only audit trail of one instance. The unique
// key (instance, task, action, operator) makes a duplicated click leave one line.
type approvalRecordV415 struct {
	ID int64 `xorm:"pk autoincr"`

	InstanceID int64 `xorm:"NOT NULL DEFAULT 0 UNIQUE(approval_record_action) INDEX"`
	TaskID     int64 `xorm:"NOT NULL DEFAULT 0 UNIQUE(approval_record_action)"`
	StepIndex  int   `xorm:"NOT NULL DEFAULT 0"`

	Action       string `xorm:"VARCHAR(30) NOT NULL UNIQUE(approval_record_action)"`
	OperatorID   int64  `xorm:"NOT NULL DEFAULT 0 UNIQUE(approval_record_action)"`
	OperatorName string `xorm:"VARCHAR(255)"`
	Comment      string `xorm:"VARCHAR(2000)"`
	Detail       string `xorm:"VARCHAR(2000)"`

	CreatedAt time.Time `xorm:"created"`
}

func (approvalRecordV415) TableName() string { return "odm_approval_record" }

func AddODMApprovalRecord(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(approvalRecordV415),
	); err != nil {
		return fmt.Errorf("同步审批记录表失败: %w", err)
	}
	return nil
}
