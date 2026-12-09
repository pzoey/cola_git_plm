// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
)

type productSchemeSnapshotV471 struct {
	ID               int64     `xorm:"pk autoincr"`
	ProductVersionID int64     `xorm:"NOT NULL INDEX"`
	Operation        string    `xorm:"VARCHAR(24) NOT NULL"`
	Description      string    `xorm:"TEXT NOT NULL"`
	BeforeData       string    `xorm:"LONGTEXT NOT NULL"`
	AfterData        string    `xorm:"LONGTEXT NOT NULL"`
	CreatedBy        int64     `xorm:"NOT NULL"`
	CreatedAt        time.Time `xorm:"created"`
}

func (productSchemeSnapshotV471) TableName() string { return "odm_product_scheme_snapshot" }

func AddODMProductSchemeSnapshots(_ context.Context, x base.EngineMigration) error {
	return x.Sync(new(productSchemeSnapshotV471))
}
