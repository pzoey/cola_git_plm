// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type productCopyOriginV472 struct {
	SourceSchemeID         int64 `xorm:"NOT NULL DEFAULT 0"`
	SourceSchemeSnapshotID int64 `xorm:"NOT NULL DEFAULT 0"`
}

func (productCopyOriginV472) TableName() string { return "odm_product" }

func AddODMProductCopyOrigin(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productCopyOriginV472))
	return err
}
