// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// offboardingRecordV448 is the audit row of one resignation handover.
type offboardingRecordV448 struct {
	ID                    int64  `xorm:"pk autoincr"`
	UserID                int64  `xorm:"NOT NULL INDEX"`
	DepartmentID          int64  `xorm:"NOT NULL DEFAULT 0"`
	SuccessorID           int64  `xorm:"NOT NULL INDEX"`
	SuccessorDepartmentID int64  `xorm:"NOT NULL DEFAULT 0"`
	CrossDepartment       bool   `xorm:"NOT NULL DEFAULT false"`
	Reason                string `xorm:"TEXT"`
	Summary               string `xorm:"TEXT"`
	PendingApprovals      string `xorm:"TEXT"`
	OperatorID            int64  `xorm:"NOT NULL DEFAULT 0"`
	CreatedUnix           int64  `xorm:"created INDEX"`
}

func (offboardingRecordV448) TableName() string { return "odm_offboarding_record" }

// AddODMOffboardingRecord creates the resignation handover audit table.
func AddODMOffboardingRecord(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(offboardingRecordV448),
	); err != nil {
		return fmt.Errorf("同步离职交接记录表失败: %w", err)
	}
	return nil
}
