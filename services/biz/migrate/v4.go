// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package migrate

import (
	"context"

	"gitea.dev/models/db"
	"gitea.dev/modules/timeutil"

	"xorm.io/xorm"
)

type productV4 struct {
	ID          int64              `xorm:"pk autoincr"`
	OrgID       int64              `xorm:"UNIQUE(org_code) INDEX NOT NULL"`
	RepoID      int64              `xorm:"UNIQUE NOT NULL"`
	Code        string             `xorm:"VARCHAR(64) UNIQUE(org_code) NOT NULL"`
	Name        string             `xorm:"VARCHAR(255) NOT NULL"`
	Category    string             `xorm:"VARCHAR(64)"`
	OwnerID     int64              `xorm:"INDEX NOT NULL"`
	Version     int64              `xorm:"NOT NULL DEFAULT 1"`
	CreatedUnix timeutil.TimeStamp `xorm:"created NOT NULL"`
	UpdatedUnix timeutil.TimeStamp `xorm:"updated NOT NULL"`
}

func (*productV4) TableName() string {
	return "biz_product"
}

func createProduct(_ context.Context, x db.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productV4))
	return err
}
