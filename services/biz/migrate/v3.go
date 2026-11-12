// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package migrate

import (
	"context"

	"gitea.dev/models/db"

	"xorm.io/xorm"
)

type issueTypeV3 struct {
	ID                 int64  `xorm:"pk autoincr"`
	OrgID              int64  `xorm:"UNIQUE(org_code) INDEX NOT NULL"`
	Code               string `xorm:"VARCHAR(64) UNIQUE(org_code) NOT NULL"`
	Name               string `xorm:"VARCHAR(128) NOT NULL"`
	Disabled           bool   `xorm:"NOT NULL DEFAULT false"`
	TemplatePath       string `xorm:"VARCHAR(255)"`
	DefaultDescription string `xorm:"TEXT"`
	Version            int64  `xorm:"NOT NULL DEFAULT 1"`
}

func (*issueTypeV3) TableName() string {
	return "biz_issue_type"
}

func createIssueType(_ context.Context, x db.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(issueTypeV3))
	return err
}
