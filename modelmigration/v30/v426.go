// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"
	"strings"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

// requirementProcessItemSourceV426 adds the source columns of a generated
// action item without changing the unique index, so the old four-column key
// can be dropped first.
type requirementProcessItemSourceV426 struct {
	ID           int64  `xorm:"pk autoincr"`
	SourceObject string `xorm:"VARCHAR(40) NOT NULL DEFAULT ''"`
	SourceID     int64  `xorm:"NOT NULL DEFAULT 0"`
}

func (requirementProcessItemSourceV426) TableName() string { return "odm_requirement_process_item" }

// requirementProcessItemV426 is the final unique key: the same template item
// of the same round may generate one row per source record.
type requirementProcessItemV426 struct {
	ID              int64  `xorm:"pk autoincr"`
	InstanceID      int64  `xorm:"NOT NULL INDEX"`
	RequirementID   int64  `xorm:"NOT NULL UNIQUE(process_item_generation)"`
	TemplateVersion int    `xorm:"NOT NULL DEFAULT 0 UNIQUE(process_item_generation)"`
	ItemKey         string `xorm:"VARCHAR(64) NOT NULL UNIQUE(process_item_generation)"`
	Round           int    `xorm:"NOT NULL UNIQUE(process_item_generation)"`
	SourceObject    string `xorm:"VARCHAR(40) NOT NULL DEFAULT '' UNIQUE(process_item_generation)"`
	SourceID        int64  `xorm:"NOT NULL DEFAULT 0 UNIQUE(process_item_generation)"`
	TaskID          int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SortOrder       int    `xorm:"NOT NULL DEFAULT 0"`
}

func (requirementProcessItemV426) TableName() string { return "odm_requirement_process_item" }

// projectTaskSourceV426 adds the source association of a generated task.
type projectTaskSourceV426 struct {
	ID           int64  `xorm:"pk autoincr"`
	SourceObject string `xorm:"VARCHAR(40) NOT NULL DEFAULT '' INDEX"`
	SourceID     int64  `xorm:"NOT NULL DEFAULT 0"`
}

func (projectTaskSourceV426) TableName() string { return "odm_project_task" }

// AddODMSchemaFillSources adds the T02 default-value source columns: each
// generated action item and task can remember the business record it was
// expanded from. The unique key of odm_requirement_process_item is rebuilt
// to include the source, so one template item may produce several tasks.
// Existing rows keep an empty source (one task per item). No business data
// is rewritten.
func AddODMSchemaFillSources(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(requirementProcessItemSourceV426),
		new(projectTaskSourceV426),
	); err != nil {
		return fmt.Errorf("同步默认填入来源列失败: %w", err)
	}
	if err := dropProcessItemGenerationIndex(ctx, x); err != nil {
		return err
	}
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(requirementProcessItemV426)); err != nil {
		return fmt.Errorf("重建行动项生成唯一索引失败: %w", err)
	}
	return nil
}

func dropProcessItemGenerationIndex(ctx context.Context, x base.EngineMigration) error {
	indexes, err := x.Dialect().GetIndexes(x.DB(), ctx, "odm_requirement_process_item")
	if err != nil {
		return fmt.Errorf("读取行动项生成索引失败: %w", err)
	}
	for name, idx := range indexes {
		if idx == nil || !isOldProcessItemGenerationIndex(name, idx.Cols) {
			continue
		}
		if _, err := x.Exec(x.Dialect().DropIndexSQL("odm_requirement_process_item", idx)); err != nil {
			return fmt.Errorf("删除行动项生成旧唯一索引失败: %w", err)
		}
	}
	return nil
}

func isOldProcessItemGenerationIndex(name string, cols []string) bool {
	if strings.Contains(strings.ToLower(name), "process_item_generation") {
		// The new unique key also uses this name after the rebuild; only drop
		// the four-column form.
		if len(cols) == 6 {
			return false
		}
		return true
	}
	want := []string{"requirement_id", "template_version", "item_key", "round"}
	if len(cols) != len(want) {
		return false
	}
	for i, col := range want {
		if !strings.EqualFold(cols[i], col) {
			return false
		}
	}
	return true
}
