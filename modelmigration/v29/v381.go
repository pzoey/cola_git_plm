// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type odmBOMUpdateRecordV381 struct {
	ID               int64     `xorm:"pk autoincr"`
	ProductVersionID int64     `xorm:"NOT NULL INDEX"`
	WorkspaceUUID    string    `xorm:"VARCHAR(36) INDEX"`
	BOMID            int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Operation        string    `xorm:"VARCHAR(20) NOT NULL INDEX"`
	BeforeData       string    `xorm:"TEXT"`
	AfterData        string    `xorm:"TEXT"`
	UpdateStatus     string    `xorm:"VARCHAR(20) NOT NULL INDEX"`
	CommitSHA        string    `xorm:"VARCHAR(64)"`
	CreatedBy        int64     `xorm:"NOT NULL"`
	CreatedAt        time.Time `xorm:"created"`
}

func (odmBOMUpdateRecordV381) TableName() string { return "odm_bom_update_record" }

// AddODMBOMWorkspaceBinding adds a nullable indexed UUID. Historical rows are not backfilled.
func AddODMBOMWorkspaceBinding(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(odmBOMUpdateRecordV381))
	return err
}
