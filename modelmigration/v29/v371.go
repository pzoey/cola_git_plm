// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"

	"time"
)

func AddODMBOMDataModel(_ context.Context, x base.EngineMigration) error {
	type BOM struct {
		ID int64 `xorm:"pk autoincr"`

		ProductVersionID int64 `xorm:"NOT NULL INDEX UNIQUE(bom_version_material)"`
		MaterialID       int64 `xorm:"NOT NULL INDEX UNIQUE(bom_version_material)"`

		Quantity string `xorm:"DECIMAL(18,6) NOT NULL"`
		Unit     string `xorm:"VARCHAR(30) NOT NULL"`
		Remark   string `xorm:"TEXT"`

		CreatedAt time.Time `xorm:"created"`
		UpdatedAt time.Time `xorm:"updated"`
	}

	type BOMUpdateRecord struct {
		ID int64 `xorm:"pk autoincr"`

		ProductVersionID int64 `xorm:"NOT NULL INDEX"`
		BOMID            int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`

		Operation string `xorm:"VARCHAR(20) NOT NULL INDEX"`

		BeforeData string `xorm:"TEXT"`
		AfterData  string `xorm:"TEXT"`

		UpdateStatus string `xorm:"VARCHAR(20) NOT NULL INDEX"`
		CommitSHA    string `xorm:"VARCHAR(64)"`

		CreatedBy int64     `xorm:"NOT NULL"`
		CreatedAt time.Time `xorm:"created"`
	}

	_, err := x.SyncWithOptions(
		xorm.SyncOptions{IgnoreDropIndices: true},
		new(BOM),
		new(BOMUpdateRecord),
	)

	return err
}
