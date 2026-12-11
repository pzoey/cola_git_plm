// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type odmTaskExecutionV486 struct {
	ExecutionObject string `xorm:"VARCHAR(40) NOT NULL DEFAULT '' INDEX(task_execution)"`
	ExecutionID     int64  `xorm:"NOT NULL DEFAULT 0 INDEX(task_execution)"`
}

func (odmTaskExecutionV486) TableName() string { return "odm_project_task" }

// AddODMTaskExecutionReferences retains all historical configurations. Only
// an explicit legacy work-item reference that still exists can be carried over.
func AddODMTaskExecutionReferences(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreConstrains: true, IgnoreDropIndices: true}, new(odmTaskExecutionV486)); err != nil {
		return err
	}
	_, err := x.Exec(`UPDATE odm_project_task SET execution_object = 'requirement', execution_id = work_item_id
		WHERE execution_object = '' AND execution_id = 0 AND business_type = 'requirement'
		AND work_item_id > 0 AND business_id = work_item_id
		AND EXISTS (SELECT 1 FROM odm_work_item WHERE odm_work_item.id = odm_project_task.work_item_id)`)
	return err
}
