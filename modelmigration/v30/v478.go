// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type orgPendingChangeV478 struct {
	ID                     int64  `xorm:"pk autoincr"`
	EmployeeID             int64  `xorm:"NOT NULL UNIQUE(org_pending_kind)"`
	UserID                 int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Kind                   string `xorm:"VARCHAR(30) NOT NULL UNIQUE(org_pending_kind)"`
	FromDepartmentID       int64  `xorm:"NOT NULL DEFAULT 0"`
	ToDepartmentID         int64  `xorm:"NOT NULL DEFAULT 0"`
	FromStatus             string `xorm:"VARCHAR(20)"`
	ToStatus               string `xorm:"VARCHAR(20)"`
	CandidateDepartmentIDs string `xorm:"TEXT"`
	ChangeKey              string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Reason                 string `xorm:"VARCHAR(255)"`
	Status                 string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'pending' INDEX"`
	SyncBatchID            int64  `xorm:"NOT NULL DEFAULT 0"`
	ResolvedBy             int64  `xorm:"NOT NULL DEFAULT 0"`
	ResolvedAt             *time.Time
	CreatedAt              time.Time `xorm:"created"`
	UpdatedAt              time.Time `xorm:"updated"`
}

func (orgPendingChangeV478) TableName() string { return "odm_org_pending_change" }

// AddODMOrgPendingChanges adds the DingTalk organization pending table (T33
// ORG-02) and drops odm_department_member: only the main department is kept,
// non-main DingTalk memberships are no longer imported.
func AddODMOrgPendingChanges(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(orgPendingChangeV478)); err != nil {
		return err
	}
	exists, err := x.IsTableExist("odm_department_member")
	if err != nil || !exists {
		return err
	}
	return x.DropTables("odm_department_member")
}
