// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/models/db"
)

// DingTalkSettings is a singleton. Credentials and the distributed sync lease never leave the server.
type DingTalkSettings struct {
	ID           int64     `xorm:"pk"`
	CorpID       string    `xorm:"'corp_id' VARCHAR(128)"`
	ClientID     string    `xorm:"'client_id' VARCHAR(128)"`
	SecretCipher string    `json:"-" xorm:"TEXT"`
	AgentID      string    `xorm:"'agent_id' VARCHAR(128)"`
	Enabled      bool
	Revision     int64     `xorm:"NOT NULL DEFAULT 0"`
	Lease        string    `json:"-" xorm:"VARCHAR(64)"`
	LeaseUntil   int64     `json:"-" xorm:"NOT NULL DEFAULT 0"`
	UpdatedAt    time.Time `xorm:"updated"`
}

func (DingTalkSettings) TableName() string { return "odm_dingtalk_settings" }

// OrganizationEmployee supplies the directory entry missing from the account-based UserOrg model.
// A nil PLMUserID is intentional: directory synchronization must never create login accounts.
type OrganizationEmployee struct {
	ID                   int64      `json:"id" xorm:"pk autoincr"`
	SourceType           string     `json:"source_type" xorm:"VARCHAR(20) NOT NULL UNIQUE(org_employee_external)"`
	ExternalUserID       string     `json:"external_user_id" xorm:"VARCHAR(128) NOT NULL UNIQUE(org_employee_external)"`
	UnionID              string     `json:"union_id" xorm:"'union_id' VARCHAR(128)"`
	PLMUserID            *int64     `json:"plm_user_id" xorm:"'plm_user_id' UNIQUE"`
	Name                 string     `json:"name" xorm:"VARCHAR(255)"`
	Mobile               string     `json:"mobile" xorm:"VARCHAR(100)"`
	Email                string     `json:"email" xorm:"VARCHAR(255)"`
	JobNumber            string     `json:"job_number" xorm:"VARCHAR(128)"`
	Title                string     `json:"title" xorm:"VARCHAR(255)"`
	SupervisorExternalID string     `json:"supervisor_external_id" xorm:"VARCHAR(128)"`
	DepartmentID         int64      `json:"department_id" xorm:"INDEX"`
	EmploymentStatus     string     `json:"employment_status" xorm:"VARCHAR(20)"`
	SyncStatus           string     `json:"sync_status" xorm:"VARCHAR(20)"`
	SyncBatchID          int64      `json:"-" xorm:"'sync_batch_id' NOT NULL DEFAULT 0 INDEX"`
	LastSyncedAt         *time.Time `json:"last_synced_at"`
	CreatedAt            time.Time  `json:"created_at" xorm:"created"`
	UpdatedAt            time.Time  `json:"updated_at" xorm:"updated"`
}

func (OrganizationEmployee) TableName() string { return "odm_org_employee" }

type DepartmentMember struct {
	ID           int64 `json:"id" xorm:"pk autoincr"`
	DepartmentID int64 `json:"department_id" xorm:"NOT NULL UNIQUE(org_department_member)"`
	EmployeeID   int64 `json:"employee_id" xorm:"NOT NULL UNIQUE(org_department_member) INDEX"`
}

func (DepartmentMember) TableName() string { return "odm_department_member" }

type OrganizationSyncLog struct {
	ID          int64      `json:"id" xorm:"pk autoincr"`
	Trigger     string     `json:"trigger" xorm:"VARCHAR(20)"`
	ActorID     int64      `json:"actor_id"`
	Status      string     `json:"status" xorm:"VARCHAR(20) INDEX"`
	StartedAt   time.Time  `json:"started_at"`
	FinishedAt  *time.Time `json:"finished_at"`
	Departments int        `json:"departments"`
	People      int        `json:"people"`
	Added       int        `json:"added"`
	Updated     int        `json:"updated"`
	Disabled    int        `json:"disabled"`
	Message     string     `json:"message" xorm:"TEXT"`
}

func (OrganizationSyncLog) TableName() string { return "odm_org_sync_log" }

func init() {
	db.RegisterModel(new(DingTalkSettings))
	db.RegisterModel(new(OrganizationEmployee))
	db.RegisterModel(new(DepartmentMember))
	db.RegisterModel(new(OrganizationSyncLog))
}
