// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type handoverRecordV480 struct {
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

func (handoverRecordV480) TableName() string { return "odm_handover_record" }

// AddODMHandoverRecords adds the transfer and resignation handover records
// (T33 ORG-06).
func AddODMHandoverRecords(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(handoverRecordV480))
	return err
}
