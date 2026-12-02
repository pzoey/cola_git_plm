// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/models/db"
)

type Department struct {
	ID                   int64      `json:"id" xorm:"pk autoincr"`
	Code                 string     `json:"code" xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Name                 string     `json:"name" xorm:"VARCHAR(255) NOT NULL"`
	ParentID             int64      `json:"parent_id" xorm:"NOT NULL DEFAULT 0 INDEX"`
	LeaderUserID         int64      `json:"leader_user_id" xorm:"NOT NULL DEFAULT 0 INDEX"`
	SortOrder            int        `json:"sort_order"`
	Status               string     `json:"status" xorm:"VARCHAR(20) NOT NULL DEFAULT 'active'"`
	Description          string     `json:"description" xorm:"TEXT"`
	SourceType           string     `json:"source_type" xorm:"VARCHAR(20) NOT NULL DEFAULT 'local' UNIQUE(org_external_department)"`
	ExternalDepartmentID *string    `json:"external_department_id,omitempty" xorm:"VARCHAR(128) UNIQUE(org_external_department)"`
	Archived             bool       `json:"-" xorm:"NOT NULL DEFAULT false"`
	ExternalLeaderIDs    string     `json:"-" xorm:"TEXT"`
	SyncStatus           string     `json:"sync_status" xorm:"VARCHAR(20)"`
	SyncBatchID          int64      `json:"-" xorm:"'sync_batch_id' NOT NULL DEFAULT 0 INDEX"`
	LastSyncedAt         *time.Time `json:"last_synced_at"`
	CreatedAt            time.Time  `json:"created_at" xorm:"created"`
	UpdatedAt            time.Time  `json:"updated_at" xorm:"updated"`
}

func (Department) TableName() string { return "odm_department" }

type UserOrg struct {
	ID                 int64 `xorm:"pk autoincr"`
	UserID             int64 `xorm:"NOT NULL UNIQUE"`
	DepartmentID       int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	DepartmentOverride bool  `xorm:"NOT NULL DEFAULT false"`
	SupervisorUserID   int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	// SupervisorOverride and EmploymentOverride mark values maintained in PLM;
	// DingTalk projection keeps them, like DepartmentOverride.
	SupervisorOverride bool   `xorm:"NOT NULL DEFAULT false"`
	EmploymentStatus   string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'active'"`
	EmploymentOverride bool   `xorm:"NOT NULL DEFAULT false"`
	// JobNumber, Title and Mobile are local business fields. DingTalk values
	// stay in odm_org_employee as reference and are only copied in when empty.
	JobNumber       string  `xorm:"VARCHAR(128) NOT NULL DEFAULT ''"`
	Title           string  `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Mobile          string  `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	SourceType      string  `xorm:"VARCHAR(20) NOT NULL DEFAULT 'local'"`
	DingTalkUserID  *string `xorm:"'dingtalk_user_id' VARCHAR(128) UNIQUE"`
	DingTalkUnionID *string `xorm:"'dingtalk_union_id' VARCHAR(128) UNIQUE"`
	LastSyncedAt    *time.Time
	CreatedAt       time.Time `xorm:"created"`
	UpdatedAt       time.Time `xorm:"updated"`
}

func (UserOrg) TableName() string { return "odm_user_org" }

func init() {
	db.RegisterModel(new(Department))
	db.RegisterModel(new(UserOrg))
}
