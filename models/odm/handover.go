// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/models/db"
)

// Kinds of HandoverRecord (T33 ORG-06).
const (
	HandoverKindTransfer = "transfer"
	HandoverKindResign   = "resign"
)

// Status values of HandoverRecord. A failed attempt rolls the whole business
// transaction back and is recorded on its own, so the pending record stays
// open and the administrator can retry.
const (
	HandoverStatusDone   = "done"
	HandoverStatusFailed = "failed"
)

// HandoverRecord is the audit row of one transfer (调动) or resignation (离职)
// handover. Modes is a JSON object keyed by the ownership category code with
// "follow" (随人走) or "stay" (留原组织, handed to the receiver); Summary is a
// JSON object with the number of records moved per category; Approvals lists
// the open approval tasks reassigned (ORG-07). BatchID groups the rows of one
// submission, PendingChangeID is the odm_org_pending_change row confirmed by
// it. It replaces odm_offboarding_record for new handovers; the old table is
// kept for history.
type HandoverRecord struct {
	ID               int64     `xorm:"pk autoincr"`
	Kind             string    `xorm:"VARCHAR(20) NOT NULL INDEX"`
	UserID           int64     `xorm:"NOT NULL INDEX"`
	FromDepartmentID int64     `xorm:"NOT NULL DEFAULT 0"`
	ToDepartmentID   int64     `xorm:"NOT NULL DEFAULT 0"`
	ReceiverID       int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CrossDepartment  bool      `xorm:"NOT NULL DEFAULT false"`
	Modes            string    `xorm:"TEXT"`
	Summary          string    `xorm:"TEXT"`
	Approvals        string    `xorm:"TEXT"`
	Status           string    `xorm:"VARCHAR(20) NOT NULL INDEX"`
	BatchID          string    `xorm:"VARCHAR(64) NOT NULL DEFAULT '' INDEX"`
	PendingChangeID  int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Reason           string    `xorm:"TEXT"`
	ErrorMessage     string    `xorm:"TEXT"`
	OperatorID       int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt        time.Time `xorm:"created INDEX"`
}

func (HandoverRecord) TableName() string { return "odm_handover_record" }

func init() {
	db.RegisterModel(new(HandoverRecord))
}
