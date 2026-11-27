// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

// Task type approval trigger values (SDD §15.3.1). T02 only stores them; the
// approval behaviour is wired in by the task and approval tasks.
const (
	TaskTypeApprovalTriggerNone            = "none"
	TaskTypeApprovalTriggerTaskResult      = "task_result_submit"
	TaskTypeApprovalTriggerWorkspaceSubmit = "workspace_submit"
)

// TaskType is the task category of the schema framework (SDD §15.3.1, §26.1).
// ID is the stable category ID used by schema definitions; Code never changes
// after creation. Types referenced by tasks are only disabled, never deleted.
type TaskType struct {
	ID               int64  `xorm:"pk autoincr"`
	Code             string `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	Name             string `xorm:"VARCHAR(100) NOT NULL"`
	Description      string `xorm:"VARCHAR(500)"`
	Enabled          bool   `xorm:"NOT NULL DEFAULT true"`
	SortOrder        int    `xorm:"NOT NULL DEFAULT 0"`
	ApprovalRequired bool   `xorm:"NOT NULL DEFAULT false"`
	ApprovalTrigger  string `xorm:"VARCHAR(40) NOT NULL DEFAULT 'none'"`
	ApprovalRuleID   int64  `xorm:"NOT NULL DEFAULT 0"`
	// ActiveSchemaVersion is the schema version used by new tasks of this
	// type; 0 means no schema is active yet.
	ActiveSchemaVersion int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedBy           int64     `xorm:"NOT NULL DEFAULT 0"`
	UpdatedBy           int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt           time.Time `xorm:"created"`
	UpdatedAt           time.Time `xorm:"updated"`
}

func (TaskType) TableName() string { return "odm_task_type" }

func init() { db.RegisterModel(new(TaskType)) }

func ListTaskTypes(ctx context.Context) ([]*TaskType, error) {
	items := make([]*TaskType, 0)
	err := db.GetEngine(ctx).Asc("sort_order", "id").Find(&items)
	return items, err
}

func GetTaskTypeByID(ctx context.Context, id int64) (*TaskType, error) {
	if id <= 0 {
		return nil, fmt.Errorf("任务分类 ID 无效")
	}
	item := new(TaskType)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("任务分类不存在")
	}
	return item, nil
}

// GetTaskTypeByCode returns nil, nil when no type has the code.
func GetTaskTypeByCode(ctx context.Context, code string) (*TaskType, error) {
	item := new(TaskType)
	has, err := db.GetEngine(ctx).Where("code = ?", code).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, nil
	}
	return item, nil
}
