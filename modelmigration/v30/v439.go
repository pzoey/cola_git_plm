// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type requirementNatureV439 struct {
	ID                  int64  `xorm:"pk autoincr"`
	Nature              string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'new' INDEX"`
	SourceRequirementID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
}

func (requirementNatureV439) TableName() string { return "odm_project_requirement" }

type requirementProcessSkippedV439 struct {
	ID          int64  `xorm:"pk autoincr"`
	SkippedJSON string `xorm:"TEXT"`
}

func (requirementProcessSkippedV439) TableName() string { return "odm_requirement_process_instance" }

// AddODMRequirementNatureAndSkippedItems adds requirement nature and the
// source requirement reference on odm_project_requirement, and skipped_json
// on odm_requirement_process_instance (T02/T03/T07). New columns only;
// existing rows keep the column defaults (nature=new, source_requirement_id=0).
func AddODMRequirementNatureAndSkippedItems(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(requirementNatureV439)); err != nil {
		return fmt.Errorf("同步需求性质和原需求引用列失败: %w", err)
	}
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(requirementProcessSkippedV439)); err != nil {
		return fmt.Errorf("同步行动项跳过记录列失败: %w", err)
	}
	return nil
}
