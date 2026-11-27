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

type requirementProcessTemplateV425 struct {
	ID                       int64     `xorm:"pk autoincr"`
	RequirementTypeID        int64     `xorm:"NOT NULL UNIQUE(process_type_version) INDEX"`
	Version                  int       `xorm:"NOT NULL UNIQUE(process_type_version)"`
	Name                     string    `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	Status                   string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'draft' INDEX"`
	Enabled                  bool      `xorm:"NOT NULL DEFAULT true"`
	RequirementSchemaVersion int       `xorm:"NOT NULL DEFAULT 0"`
	ConfigJSON               string    `xorm:"TEXT"`
	Note                     string    `xorm:"VARCHAR(500)"`
	CreatedBy                int64     `xorm:"NOT NULL DEFAULT 0"`
	UpdatedBy                int64     `xorm:"NOT NULL DEFAULT 0"`
	PublishedBy              int64     `xorm:"NOT NULL DEFAULT 0"`
	PublishedAt              time.Time `xorm:"DATETIME"`
	CreatedAt                time.Time `xorm:"created"`
	UpdatedAt                time.Time `xorm:"updated"`
}

func (requirementProcessTemplateV425) TableName() string { return "odm_requirement_process_template" }

type requirementProcessInstanceV425 struct {
	ID                int64     `xorm:"pk autoincr"`
	RequirementID     int64     `xorm:"NOT NULL UNIQUE(process_requirement_round)"`
	Round             int       `xorm:"NOT NULL UNIQUE(process_requirement_round)"`
	TemplateID        int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	TemplateVersion   int       `xorm:"NOT NULL DEFAULT 0"`
	RequirementTypeID int64     `xorm:"NOT NULL DEFAULT 0"`
	ItemsJSON         string    `xorm:"TEXT"`
	CreatedBy         int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt         time.Time `xorm:"created"`
}

func (requirementProcessInstanceV425) TableName() string { return "odm_requirement_process_instance" }

type requirementProcessItemV425 struct {
	ID              int64     `xorm:"pk autoincr"`
	InstanceID      int64     `xorm:"NOT NULL INDEX"`
	RequirementID   int64     `xorm:"NOT NULL UNIQUE(process_item_generation)"`
	TemplateVersion int       `xorm:"NOT NULL DEFAULT 0 UNIQUE(process_item_generation)"`
	ItemKey         string    `xorm:"VARCHAR(64) NOT NULL UNIQUE(process_item_generation)"`
	Round           int       `xorm:"NOT NULL UNIQUE(process_item_generation)"`
	TaskID          int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SortOrder       int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt       time.Time `xorm:"created"`
}

func (requirementProcessItemV425) TableName() string { return "odm_requirement_process_item" }

// projectTaskProcessV425 lists only the columns T07 adds to odm_project_task.
type projectTaskProcessV425 struct {
	ID                     int64  `xorm:"pk autoincr"`
	ProcessInstanceID      int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProcessItemID          int64  `xorm:"NOT NULL DEFAULT 0"`
	ProcessTemplateID      int64  `xorm:"NOT NULL DEFAULT 0"`
	ProcessTemplateVersion int    `xorm:"NOT NULL DEFAULT 0"`
	ProcessItemKey         string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	ProcessConfigJSON      string `xorm:"TEXT"`
}

func (projectTaskProcessV425) TableName() string { return "odm_project_task" }

// AddODMRequirementProcessTemplates adds the T07 tables: versioned action
// item templates per requirement category, the process instance snapshot of
// a requirement, and the generated items with their idempotency key; and the
// process columns of odm_project_task. No template or business category data
// is written; existing tasks keep empty process columns.
func AddODMRequirementProcessTemplates(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(requirementProcessTemplateV425),
		new(requirementProcessInstanceV425),
		new(requirementProcessItemV425),
		new(projectTaskProcessV425),
	); err != nil {
		return fmt.Errorf("同步需求行动项模板表失败: %w", err)
	}
	return nil
}
