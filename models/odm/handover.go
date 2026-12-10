// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/models/db"
)

// HandoverRecord is the table created by migration v480 for the transfer
// (调动) and resignation handover of T33 ORG-06. The transfer handover is not
// built yet and the resignation dialog keeps writing odm_offboarding_record,
// so nothing writes this table today; it is kept (migration v480 is already
// released) for the transfer handover to come. Modes is a JSON object of
// ownership category code to follow / stay, Summary the number of records moved
// per category, Approvals the approval tasks reassigned; BatchID groups one
// submission and PendingChangeID names the odm_org_pending_change row it
// confirms.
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
