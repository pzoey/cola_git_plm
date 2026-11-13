// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package migrate

import (
	"context"

	"gitea.dev/models/db"
	"gitea.dev/modules/timeutil"

	"xorm.io/xorm"
)

type draftV6 struct {
	ID          int64              `xorm:"pk autoincr"`
	OrgID       int64              `xorm:"INDEX NOT NULL"`
	RepoID      int64              `xorm:"UNIQUE(repo_request) INDEX NOT NULL"`
	RequestID   string             `xorm:"VARCHAR(36) UNIQUE(repo_request) NOT NULL"`
	Name        string             `xorm:"VARCHAR(128) NOT NULL"`
	Title       string             `xorm:"VARCHAR(128) NOT NULL"`
	OwnerID     int64              `xorm:"NOT NULL"`
	BaseSHA     string             `xorm:"VARCHAR(64) NOT NULL"`
	Ready       bool               `xorm:"NOT NULL DEFAULT false"`
	CreatedUnix timeutil.TimeStamp `xorm:"created NOT NULL"`
}

func (*draftV6) TableName() string { return "biz_draft" }

type draftSaveV6 struct {
	ID          int64              `xorm:"pk autoincr"`
	OrgID       int64              `xorm:"UNIQUE(org_request) INDEX NOT NULL"`
	RepoID      int64              `xorm:"INDEX NOT NULL"`
	DraftID     int64              `xorm:"INDEX NOT NULL"`
	RequestID   string             `xorm:"VARCHAR(36) UNIQUE(org_request) NOT NULL"`
	ActorID     int64              `xorm:"NOT NULL"`
	ExpectedSHA string             `xorm:"VARCHAR(64) NOT NULL"`
	NewSHA      string             `xorm:"VARCHAR(64)"`
	ContentHash string             `xorm:"VARCHAR(64) NOT NULL"`
	Reason      string             `xorm:"TEXT NOT NULL"`
	Message     string             `xorm:"LONGTEXT NOT NULL"`
	Applied     bool               `xorm:"NOT NULL DEFAULT false"`
	CreatedUnix timeutil.TimeStamp `xorm:"created NOT NULL"`
}

func (*draftSaveV6) TableName() string { return "biz_draft_save" }

func createDraft(_ context.Context, x db.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(draftV6), new(draftSaveV6))
	return err
}
