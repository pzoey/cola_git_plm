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

// projectTaskRequirementV422 lists only the columns T04 adds to
// odm_project_task; Sync adds missing columns and indexes and never drops
// existing ones.
type projectTaskRequirementV422 struct {
	ID            int64     `xorm:"pk autoincr"`
	RequirementID int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	TaskTypeID    int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SchemaVersion int       `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON       string    `xorm:"TEXT"`
	ReleasedAt    time.Time `xorm:"DATETIME"`
	ReleasedBy    int64     `xorm:"NOT NULL DEFAULT 0"`
}

func (projectTaskRequirementV422) TableName() string { return "odm_project_task" }

// AddODMProjectTaskRequirementFields adds the T04 task columns: the owning
// requirement, the stable task category ID with its schema version and
// extension JSON, and the release time and user of planned tasks.
//
// Backfill only uses facts that are certain:
//   - task_type_id comes from odm_task_type.code = task_type;
//   - requirement_id is filled only for rows whose legacy polymorphic owner is
//     a requirement (business_type = 'requirement') that still exists.
//
// Every other historical task keeps requirement_id = 0 and stays viewable; its
// requirement is linked by hand once the owner is confirmed. Existing tasks
// keep their status (no task becomes planned) and schema version 0.
func AddODMProjectTaskRequirementFields(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(projectTaskRequirementV422)); err != nil {
		return fmt.Errorf("同步任务需求字段失败: %w", err)
	}
	if _, err := x.Exec(`UPDATE odm_project_task SET task_type_id = (
			SELECT t.id FROM odm_task_type t WHERE t.code = odm_project_task.task_type
		) WHERE task_type_id = 0 AND task_type IS NOT NULL AND task_type <> ''
		AND EXISTS (SELECT 1 FROM odm_task_type t2 WHERE t2.code = odm_project_task.task_type)`); err != nil {
		return fmt.Errorf("回填任务分类 ID 失败: %w", err)
	}
	if _, err := x.Exec(`UPDATE odm_project_task SET requirement_id = business_id
		WHERE requirement_id = 0 AND business_type = 'requirement' AND business_id > 0
		AND EXISTS (SELECT 1 FROM odm_project_requirement r WHERE r.id = odm_project_task.business_id)`); err != nil {
		return fmt.Errorf("回填任务所属需求失败: %w", err)
	}
	return nil
}
