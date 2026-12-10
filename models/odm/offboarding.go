// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import "gitea.dev/models/db"

// OffboardingRecord is the audit row of one resignation handover: who left,
// who took over, whether the successor came from another department (then a
// reason is required), and how many records of each kind were handed over.
// Summary is a JSON object keyed by the handover item code; PendingApprovals
// lists the open approval tasks that were reassigned to the successor
// (ORG-07).
type OffboardingRecord struct {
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

func (OffboardingRecord) TableName() string { return "odm_offboarding_record" }

func init() {
	db.RegisterModel(new(OffboardingRecord))
}
