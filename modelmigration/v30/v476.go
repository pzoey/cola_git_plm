// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type mailLocalViewV476 struct {
	Starred      bool   `xorm:"NOT NULL DEFAULT false"`
	Archived     bool   `xorm:"NOT NULL DEFAULT false"`
	Trashed      bool   `xorm:"NOT NULL DEFAULT false"`
	ReferenceIDs string `xorm:"TEXT"`
}

func (mailLocalViewV476) TableName() string { return "odm_mail_message" }

func AddODMMailLocalViews(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(mailLocalViewV476))
	return err
}
