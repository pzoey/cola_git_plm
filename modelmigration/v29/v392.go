// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/builder"
	"xorm.io/xorm"
)

// Frozen partial schema; preserve the existing mail indexes and payload.
type mailMessageV392 struct {
	ID               int64  `xorm:"pk autoincr"`
	ProcessStatus    string `xorm:"VARCHAR(24) NOT NULL DEFAULT 'pending' INDEX"`
	ProcessUpdatedAt time.Time
}

func (mailMessageV392) TableName() string { return "odm_mail_message" }

func AddMailProcessStatus(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true, IgnoreConstrains: true}, new(mailMessageV392)); err != nil {
		return err
	}
	// Restartable: only backfill unset values, never reset a user's explicit status.
	_, err := x.Where(builder.Or(builder.Eq{"process_status": ""}, builder.IsNull{"process_status"})).
		Cols("process_status").Update(&mailMessageV392{ProcessStatus: "pending"})
	return err
}
