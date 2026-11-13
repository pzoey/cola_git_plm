// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package migrate

import (
	"context"

	"gitea.dev/models/db"
	"gitea.dev/modules/timeutil"

	"xorm.io/xorm"
)

type productInitializationV5 struct {
	ID          int64  `xorm:"pk autoincr"`
	OrgID       int64  `xorm:"UNIQUE(org_request) UNIQUE(org_code) NOT NULL"`
	RequestID   string `xorm:"VARCHAR(36) UNIQUE(org_request) NOT NULL"`
	Code        string `xorm:"VARCHAR(64) UNIQUE(org_code) NOT NULL"`
	Name        string `xorm:"VARCHAR(255) NOT NULL"`
	Category    string `xorm:"VARCHAR(64)"`
	OwnerID     int64  `xorm:"NOT NULL"`
	ActorID     int64  `xorm:"NOT NULL"`
	RepoID      int64  `xorm:"INDEX"`
	ProductID   int64
	InitSHA     string             `xorm:"VARCHAR(64)"`
	Stage       string             `xorm:"VARCHAR(32) NOT NULL"`
	Failed      bool               `xorm:"NOT NULL DEFAULT false"`
	FailureCode string             `xorm:"VARCHAR(64)"`
	CreatedUnix timeutil.TimeStamp `xorm:"created NOT NULL"`
	UpdatedUnix timeutil.TimeStamp `xorm:"updated NOT NULL"`
}

func (*productInitializationV5) TableName() string {
	return "biz_product_initialization"
}

func createProductInitialization(_ context.Context, x db.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productInitializationV5))
	return err
}
