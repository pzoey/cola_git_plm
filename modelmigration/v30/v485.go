// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type approvalInstanceV485 struct {
	FlowKind string `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
}

func (approvalInstanceV485) TableName() string { return "odm_approval_instance" }

type approvalTaskV485 struct {
	StepKind string `xorm:"VARCHAR(20) NOT NULL DEFAULT ''"`
}

func (approvalTaskV485) TableName() string { return "odm_approval_task" }

type workItemV485 struct {
	LeadReviewInstanceID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
}

func (workItemV485) TableName() string { return "odm_work_item" }

// AddODMLeadReviewFlowKind adds the code-generated flow kind of an approval
// instance (T34 lead_review), the step kind of a task (acknowledge or
// approve) and the lead review round that created an initial work item.
// Existing rows keep the empty / zero defaults and behave as before.
func AddODMLeadReviewFlowKind(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{
		IgnoreConstrains:  true,
		IgnoreDropIndices: true, // the beans only describe the new columns
	}, new(approvalInstanceV485), new(approvalTaskV485), new(workItemV485))
	return err
}
