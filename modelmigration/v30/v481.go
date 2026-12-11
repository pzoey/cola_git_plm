// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type approvalInstanceV481 struct {
	BusinessSnapshotJSON    string `xorm:"LONGTEXT"`
	BusinessSnapshotVersion int    `xorm:"NOT NULL DEFAULT 0"`
}

func (approvalInstanceV481) TableName() string { return "odm_approval_instance" }

type approvalTaskV481 struct {
	TaskKind          string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'normal'"`
	ParentTaskID      int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	AssignmentVersion int    `xorm:"NOT NULL DEFAULT 0"`
}

func (approvalTaskV481) TableName() string { return "odm_approval_task" }

// AddODMApprovalSnapshotAndTaskKind adds the frozen submission snapshot of an
// approval instance and the task kind, parent task and assignment version that
// add-sign and transfer need (APR-01). Existing instances keep version 0, which
// the detail page reads as "no submission snapshot"; nothing is backfilled.
func AddODMApprovalSnapshotAndTaskKind(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{
		IgnoreConstrains:  true,
		IgnoreDropIndices: true, // the beans only describe the new columns
	}, new(approvalInstanceV481), new(approvalTaskV481))
	return err
}
