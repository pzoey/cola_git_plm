// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
	"xorm.io/xorm/schemas"
)

type approvalRecordV482 struct {
	ActionRequestKey string `xorm:"VARCHAR(200)"`
	FromUserID       int64  `xorm:"NOT NULL DEFAULT 0"`
	ToUserID         int64  `xorm:"NOT NULL DEFAULT 0"`
}

func (approvalRecordV482) TableName() string { return "odm_approval_record" }

// ReplaceODMApprovalRecordActionKey replaces the unique key of approval
// records (APR-02). The old UNIQUE(instance_id, task_id, action, operator_id)
// rejected legitimate repeats, such as one administrator approving two steps
// or one approver transferring a task back after it returned to them. Each
// record now carries its own request key instead; existing rows get
// "legacy:<id>". The transfer source and target are added as columns.
//
// Every step only runs when needed, so a re-run after a partial failure is safe:
// columns are added by Sync, the backfill only touches rows without a key, the
// old index is dropped only when it exists and the new one created only when
// it does not.
func ReplaceODMApprovalRecordActionKey(ctx context.Context, x base.EngineMigration) error {
	const table = "odm_approval_record"
	if _, err := x.SyncWithOptions(xorm.SyncOptions{
		IgnoreConstrains:  true,
		IgnoreDropIndices: true, // the bean only describes the new columns
	}, new(approvalRecordV482)); err != nil {
		return err
	}

	backfill := "UPDATE odm_approval_record SET action_request_key = 'legacy:' || CAST(id AS VARCHAR(20)) WHERE action_request_key IS NULL OR action_request_key = ''"
	switch x.Dialect().URI().DBType {
	case schemas.MYSQL, schemas.MSSQL:
		backfill = "UPDATE odm_approval_record SET action_request_key = CONCAT('legacy:', id) WHERE action_request_key IS NULL OR action_request_key = ''"
	}
	if _, err := x.Exec(backfill); err != nil {
		return err
	}

	// GetIndexes strips the UQE_odm_approval_record_ prefix from the names.
	indexes, err := x.Dialect().GetIndexes(x.DB(), ctx, table)
	if err != nil {
		return err
	}
	if idx, ok := indexes["approval_record_action"]; ok {
		if _, err := x.Exec(x.Dialect().DropIndexSQL(table, idx)); err != nil {
			return err
		}
	}
	if _, ok := indexes["action_request_key"]; !ok {
		// Named like the model tag `UNIQUE`: UQE_odm_approval_record_action_request_key.
		newIndex := schemas.NewIndex("action_request_key", schemas.UniqueType)
		newIndex.AddColumn("action_request_key")
		if _, err := x.Exec(x.Dialect().CreateIndexSQL(table, newIndex)); err != nil {
			return err
		}
	}
	return nil
}
