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

// requirementCategoryV421 lists only the columns T03 adds to
// odm_project_requirement; Sync adds missing columns and indexes and never
// drops existing ones.
type requirementCategoryV421 struct {
	ID                   int64     `xorm:"pk autoincr"`
	RequirementTypeID    int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SchemaVersion        int       `xorm:"NOT NULL DEFAULT 0"`
	ExtJSON              string    `xorm:"TEXT"`
	Priority             string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'normal' INDEX"`
	ExpectedCompletionAt time.Time `xorm:"DATETIME"`
	UpdatedBy            int64     `xorm:"NOT NULL DEFAULT 0"`
}

func (requirementCategoryV421) TableName() string { return "odm_project_requirement" }

// AddODMRequirementCategoryFields adds the T03 requirement columns: the stable
// category ID, the category schema version and extension JSON, priority,
// expected completion date and the last editor. The category ID is filled from
// the stored category name where a category of that name exists; records
// without a match keep 0 and show the name only. Existing records keep schema
// version 0 (no extension fields).
func AddODMRequirementCategoryFields(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(requirementCategoryV421)); err != nil {
		return fmt.Errorf("同步需求分类字段失败: %w", err)
	}
	if _, err := x.Exec("UPDATE odm_project_requirement SET priority = 'normal' WHERE priority IS NULL OR priority = ''"); err != nil {
		return fmt.Errorf("回填需求优先级失败: %w", err)
	}
	if _, err := x.Exec(`UPDATE odm_project_requirement SET requirement_type_id = (
			SELECT t.id FROM odm_requirement_type t WHERE t.name = odm_project_requirement.requirement_type
		) WHERE requirement_type_id = 0 AND requirement_type IS NOT NULL AND requirement_type <> ''
		AND EXISTS (SELECT 1 FROM odm_requirement_type t2 WHERE t2.name = odm_project_requirement.requirement_type)`); err != nil {
		return fmt.Errorf("回填需求分类 ID 失败: %w", err)
	}
	return nil
}
