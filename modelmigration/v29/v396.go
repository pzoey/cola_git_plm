// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type departmentV396 struct {
	ID                   int64     `xorm:"pk autoincr"`
	Code                 string    `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Name                 string    `xorm:"VARCHAR(255) NOT NULL"`
	ParentID             int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	LeaderUserID         int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SortOrder            int
	Status               string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'active'"`
	Description          string    `xorm:"TEXT"`
	SourceType           string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'local' UNIQUE(org_external_department)"`
	ExternalDepartmentID *string   `xorm:"VARCHAR(128) UNIQUE(org_external_department)"`
	Archived             bool      `xorm:"NOT NULL DEFAULT false"`
	CreatedAt            time.Time `xorm:"created"`
	UpdatedAt            time.Time `xorm:"updated"`
}

func (departmentV396) TableName() string { return "odm_department" }

type userOrgV396 struct {
	ID               int64     `xorm:"pk autoincr"`
	UserID           int64     `xorm:"NOT NULL UNIQUE"`
	DepartmentID     int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SupervisorUserID int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	EmploymentStatus string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'active'"`
	SourceType       string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'local'"`
	DingTalkUserID    *string   `xorm:"'dingtalk_user_id' VARCHAR(128) UNIQUE"`
	DingTalkUnionID   *string   `xorm:"'dingtalk_union_id' VARCHAR(128) UNIQUE"`
	LastSyncedAt     *time.Time
	CreatedAt        time.Time `xorm:"created"`
	UpdatedAt        time.Time `xorm:"updated"`
}

func (userOrgV396) TableName() string { return "odm_user_org" }

func AddEnterpriseOrganization(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(departmentV396), new(userOrgV396))
	return err
}
