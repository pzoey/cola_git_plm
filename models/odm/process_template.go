// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

// Process template states (T07). A published version is immutable; a
// disabled published version is no longer used for new requirements.
const (
	ProcessTemplateStatusDraft     = "draft"
	ProcessTemplateStatusPublished = "published"
)

// RequirementProcessTemplate is one version of the action item template of
// a requirement category (SDD §26.1). ConfigJSON holds the normalized action
// items with their task category, default assignee rule, plan offsets, order,
// start conditions and the two groups of completion fields.
type RequirementProcessTemplate struct {
	ID                int64  `xorm:"pk autoincr"`
	RequirementTypeID int64  `xorm:"'work_item_type_id' NOT NULL UNIQUE(process_type_version) INDEX"`
	Version           int    `xorm:"NOT NULL UNIQUE(process_type_version)"`
	Name              string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	Status            string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'draft' INDEX"`
	Enabled           bool   `xorm:"NOT NULL DEFAULT true"`
	// RequirementSchemaVersion is the requirement category schema version the
	// field references were checked against when the version was saved.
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

func (RequirementProcessTemplate) TableName() string { return "odm_work_item_process_template" }

// IsPublished reports whether the version is immutable.
func (t *RequirementProcessTemplate) IsPublished() bool {
	return t.Status == ProcessTemplateStatusPublished
}

// RequirementProcessInstance is the snapshot taken when a requirement is
// created from a template: the template version and the action items as the
// creator adjusted them (SDD §26.5). Round numbers later generations.
type RequirementProcessInstance struct {
	ID                int64  `xorm:"pk autoincr"`
	RequirementID     int64  `xorm:"'work_item_id' NOT NULL UNIQUE(process_requirement_round)"`
	Round             int    `xorm:"NOT NULL UNIQUE(process_requirement_round)"`
	TemplateID        int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	TemplateVersion   int    `xorm:"NOT NULL DEFAULT 0"`
	RequirementTypeID int64  `xorm:"'work_item_type_id' NOT NULL DEFAULT 0"`
	ItemsJSON         string `xorm:"TEXT"`
	// SkippedJSON is the skipped action items and reasons of a change
	// requirement (PRD §26.7). New requirements leave it empty.
	SkippedJSON string    `xorm:"TEXT"`
	CreatedBy   int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt   time.Time `xorm:"created"`
}

func (RequirementProcessInstance) TableName() string { return "odm_work_item_process_instance" }

// RequirementProcessItem records one generated action item. The unique key
// (requirement, template version, item key, round, source object, source id)
// makes generation idempotent: the same item of the same round never produces
// a second task for the same source record. SourceObject and SourceID are
// empty when the item was not expanded from a relation path.
type RequirementProcessItem struct {
	ID              int64     `xorm:"pk autoincr"`
	InstanceID      int64     `xorm:"NOT NULL INDEX"`
	RequirementID   int64     `xorm:"'work_item_id' NOT NULL UNIQUE(process_item_generation)"`
	TemplateVersion int       `xorm:"NOT NULL DEFAULT 0 UNIQUE(process_item_generation)"`
	ItemKey         string    `xorm:"VARCHAR(64) NOT NULL UNIQUE(process_item_generation)"`
	Round           int       `xorm:"NOT NULL UNIQUE(process_item_generation)"`
	SourceObject    string    `xorm:"VARCHAR(40) NOT NULL DEFAULT '' UNIQUE(process_item_generation)"`
	SourceID        int64     `xorm:"NOT NULL DEFAULT 0 UNIQUE(process_item_generation)"`
	TaskID          int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SortOrder       int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt       time.Time `xorm:"created"`
}

func (RequirementProcessItem) TableName() string { return "odm_work_item_process_item" }

func init() {
	db.RegisterModel(new(RequirementProcessTemplate))
	db.RegisterModel(new(RequirementProcessInstance))
	db.RegisterModel(new(RequirementProcessItem))
}

// ListRequirementProcessTemplates returns the versions of a category, newest first.
func ListRequirementProcessTemplates(ctx context.Context, requirementTypeID int64) ([]*RequirementProcessTemplate, error) {
	items := make([]*RequirementProcessTemplate, 0)
	if err := db.GetEngine(ctx).Where("work_item_type_id = ?", requirementTypeID).Desc("version").Find(&items); err != nil {
		return nil, fmt.Errorf("查询行动项模板失败: %w", err)
	}
	return items, nil
}

// GetRequirementProcessTemplate returns one version, or nil when missing.
func GetRequirementProcessTemplate(ctx context.Context, requirementTypeID int64, version int) (*RequirementProcessTemplate, error) {
	item := new(RequirementProcessTemplate)
	has, err := db.GetEngine(ctx).Where("work_item_type_id = ? AND version = ?", requirementTypeID, version).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询行动项模板失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// GetRequirementProcessTemplateByID returns a version by row id, or nil.
func GetRequirementProcessTemplateByID(ctx context.Context, id int64) (*RequirementProcessTemplate, error) {
	item := new(RequirementProcessTemplate)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询行动项模板失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// GetActiveRequirementProcessTemplate returns the newest published, enabled
// version of the category, or nil when the category has none.
func GetActiveRequirementProcessTemplate(ctx context.Context, requirementTypeID int64) (*RequirementProcessTemplate, error) {
	if requirementTypeID <= 0 {
		return nil, nil
	}
	item := new(RequirementProcessTemplate)
	has, err := db.GetEngine(ctx).
		Where("work_item_type_id = ? AND status = ? AND enabled = ?", requirementTypeID, ProcessTemplateStatusPublished, true).
		Desc("version").Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询行动项模板失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// MaxRequirementProcessTemplateVersion returns the highest version number.
func MaxRequirementProcessTemplateVersion(ctx context.Context, requirementTypeID int64) (int, error) {
	item := new(RequirementProcessTemplate)
	has, err := db.GetEngine(ctx).Where("work_item_type_id = ?", requirementTypeID).Desc("version").Get(item)
	if err != nil {
		return 0, fmt.Errorf("查询行动项模板失败: %w", err)
	}
	if !has {
		return 0, nil
	}
	return item.Version, nil
}

// GetRequirementProcessInstance returns the instance of a requirement round, or nil.
func GetRequirementProcessInstance(ctx context.Context, requirementID int64, round int) (*RequirementProcessInstance, error) {
	item := new(RequirementProcessInstance)
	has, err := db.GetEngine(ctx).Where("work_item_id = ? AND round = ?", requirementID, round).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询需求行动项实例失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}
