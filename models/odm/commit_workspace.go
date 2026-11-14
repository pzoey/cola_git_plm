// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/models/db"
)

// CommitWorkspace stores pending engineering file changes
// before they are committed to the product version branch.
type CommitWorkspace struct {
	ID int64 `xorm:"pk autoincr"`

	WorkspaceUUID string `xorm:"VARCHAR(36) UNIQUE NOT NULL"`

	ProductID        int64 `xorm:"NOT NULL INDEX"`
	ProductVersionID int64 `xorm:"NOT NULL INDEX"`
	RepoID           int64 `xorm:"NOT NULL INDEX"`

	OwnerUserID int64 `xorm:"NOT NULL INDEX(workspace_owner_version_status)"`

	BranchName   string `xorm:"VARCHAR(255) NOT NULL"`
	BaseCommitID string `xorm:"VARCHAR(64) NOT NULL"`

	ChangesJSON string `xorm:"TEXT"`

	Status string `xorm:"VARCHAR(20) NOT NULL INDEX(workspace_owner_version_status)"`

	ExpiresAt time.Time `xorm:"DATETIME"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (CommitWorkspace) TableName() string {
	return "odm_commit_workspace"
}

func init() {
	db.RegisterModel(new(CommitWorkspace))
}
