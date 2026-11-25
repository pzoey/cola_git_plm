// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// businessChangeRecordV416 stores the field-level change history of one business
// record. expire_at carries the 30 day retention so the daily cleanup job is a
// single indexed delete.
type businessChangeRecordV416 struct {
	ID int64 `xorm:"pk autoincr"`

	BusinessType string `xorm:"VARCHAR(100) NOT NULL INDEX(business_change_object)"`
	BusinessID   int64  `xorm:"NOT NULL DEFAULT 0 INDEX(business_change_object)"`

	Operation    string `xorm:"VARCHAR(20) NOT NULL"`
	OperatorID   int64  `xorm:"NOT NULL DEFAULT 0"`
	OperatorName string `xorm:"VARCHAR(255)"`

	ChangedFields  string `xorm:"TEXT"`
	SnapshotBefore string `xorm:"TEXT"`
	SnapshotAfter  string `xorm:"TEXT"`

	TraceID  string    `xorm:"VARCHAR(64) INDEX"`
	ExpireAt time.Time `xorm:"INDEX"`

	CreatedAt time.Time `xorm:"created"`
}

func (businessChangeRecordV416) TableName() string { return "odm_business_change_record" }

func AddODMBusinessChangeRecord(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(businessChangeRecordV416),
	); err != nil {
		return fmt.Errorf("同步业务变更历史表失败: %w", err)
	}
	return nil
}
