// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/models/db"
)

// Kinds of OrgPendingChange (T33 ORG-02).
const (
	// OrgPendingMainDepartment: DingTalk did not give a usable main department;
	// an administrator confirms one of the candidate departments.
	OrgPendingMainDepartment = "main_department"
	// OrgPendingDepartmentChange: the DingTalk main department differs from the
	// account's department. It takes effect only through the transfer handover (ORG-06).
	OrgPendingDepartmentChange = "department_change"
	// OrgPendingEmploymentChange: DingTalk reports another employment status
	// (usually resigned). It takes effect only through the handover (ORG-06).
	OrgPendingEmploymentChange = "employment_change"
)

// Status values of OrgPendingChange.
const (
	OrgPendingOpen      = "pending"
	OrgPendingConfirmed = "confirmed"
	OrgPendingObsolete  = "obsolete"
)

// OrgPendingChange is one DingTalk change that synchronization must not apply
// on its own. There is at most one row per employee and kind; ChangeKey
// identifies the concrete change so a repeated sync does not create or reopen
// anything.
type OrgPendingChange struct {
	ID                     int64      `json:"id" xorm:"pk autoincr"`
	EmployeeID             int64      `json:"employee_id" xorm:"NOT NULL UNIQUE(org_pending_kind)"`
	UserID                 int64      `json:"user_id" xorm:"NOT NULL DEFAULT 0 INDEX"`
	Kind                   string     `json:"kind" xorm:"VARCHAR(30) NOT NULL UNIQUE(org_pending_kind)"`
	FromDepartmentID       int64      `json:"from_department_id" xorm:"NOT NULL DEFAULT 0"`
	ToDepartmentID         int64      `json:"to_department_id" xorm:"NOT NULL DEFAULT 0"`
	FromStatus             string     `json:"from_status" xorm:"VARCHAR(20)"`
	ToStatus               string     `json:"to_status" xorm:"VARCHAR(20)"`
	CandidateDepartmentIDs string     `json:"candidate_department_ids" xorm:"TEXT"`
	ChangeKey              string     `json:"change_key" xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Reason                 string     `json:"reason" xorm:"VARCHAR(255)"`
	Status                 string     `json:"status" xorm:"VARCHAR(20) NOT NULL DEFAULT 'pending' INDEX"`
	SyncBatchID            int64      `json:"sync_batch_id" xorm:"NOT NULL DEFAULT 0"`
	ResolvedBy             int64      `json:"resolved_by" xorm:"NOT NULL DEFAULT 0"`
	ResolvedAt             *time.Time `json:"resolved_at"`
	CreatedAt              time.Time  `json:"created_at" xorm:"created"`
	UpdatedAt              time.Time  `json:"updated_at" xorm:"updated"`
}

func (OrgPendingChange) TableName() string { return "odm_org_pending_change" }

func init() {
	db.RegisterModel(new(OrgPendingChange))
}
