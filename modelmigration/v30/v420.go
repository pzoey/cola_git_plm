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

// requirementTypeCodeV420 adds the code column without the unique index so
// existing rows can be backfilled first.
type requirementTypeCodeV420 struct {
	ID                  int64  `xorm:"pk autoincr"`
	Code                string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	ActiveSchemaVersion int    `xorm:"NOT NULL DEFAULT 0"`
}

func (requirementTypeCodeV420) TableName() string { return "odm_requirement_type" }

// requirementTypeV420 is the final shape of odm_requirement_type.
type requirementTypeV420 struct {
	ID                  int64     `xorm:"pk autoincr"`
	Code                string    `xorm:"VARCHAR(64) NOT NULL DEFAULT '' UNIQUE"`
	Name                string    `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Description         string    `xorm:"TEXT"`
	Status              string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled'"`
	SortOrder           int       `xorm:"NOT NULL DEFAULT 0"`
	ActiveSchemaVersion int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt           time.Time `xorm:"created"`
	UpdatedAt           time.Time `xorm:"updated"`
}

func (requirementTypeV420) TableName() string { return "odm_requirement_type" }

type taskTypeV420 struct {
	ID                  int64     `xorm:"pk autoincr"`
	Code                string    `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	Name                string    `xorm:"VARCHAR(100) NOT NULL"`
	Description         string    `xorm:"VARCHAR(500)"`
	Enabled             bool      `xorm:"NOT NULL DEFAULT true"`
	SortOrder           int       `xorm:"NOT NULL DEFAULT 0"`
	ApprovalRequired    bool      `xorm:"NOT NULL DEFAULT false"`
	ApprovalTrigger     string    `xorm:"VARCHAR(40) NOT NULL DEFAULT 'none'"`
	ApprovalRuleID      int64     `xorm:"NOT NULL DEFAULT 0"`
	ActiveSchemaVersion int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedBy           int64     `xorm:"NOT NULL DEFAULT 0"`
	UpdatedBy           int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt           time.Time `xorm:"created"`
	UpdatedAt           time.Time `xorm:"updated"`
}

func (taskTypeV420) TableName() string { return "odm_task_type" }

type schemaDefinitionV420 struct {
	ID          int64     `xorm:"pk autoincr"`
	ObjectType  string    `xorm:"VARCHAR(30) NOT NULL UNIQUE(schema_category_version) INDEX(schema_category)"`
	CategoryID  int64     `xorm:"NOT NULL UNIQUE(schema_category_version) INDEX(schema_category)"`
	Version     int       `xorm:"NOT NULL UNIQUE(schema_category_version)"`
	Status      string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'draft' INDEX"`
	Enabled     bool      `xorm:"NOT NULL DEFAULT true"`
	SchemaJSON  string    `xorm:"TEXT NOT NULL"`
	ContentHash string    `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	Source      string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'admin'"`
	Note        string    `xorm:"VARCHAR(500)"`
	CreatedBy   int64     `xorm:"NOT NULL DEFAULT 0"`
	UpdatedBy   int64     `xorm:"NOT NULL DEFAULT 0"`
	PublishedBy int64     `xorm:"NOT NULL DEFAULT 0"`
	PublishedAt time.Time `xorm:"DATETIME"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (schemaDefinitionV420) TableName() string { return "odm_schema_definition" }

// AddODMCategorySchemas adds the category schema framework of T02: a stable
// code and active schema version on requirement types, the task type table of
// SDD §15.3.1 with the approval and work types, and the versioned schema
// definition table. Schema rows themselves come from the startup
// initialization, which only inserts missing standard versions.
func AddODMCategorySchemas(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(requirementTypeCodeV420)); err != nil {
		return fmt.Errorf("同步需求分类编码列失败: %w", err)
	}
	rows := make([]*requirementTypeCodeV420, 0)
	if err := x.Table("odm_requirement_type").Where("code = '' OR code IS NULL").Cols("id").Find(&rows); err != nil {
		return fmt.Errorf("读取需求分类失败: %w", err)
	}
	for _, row := range rows {
		if _, err := x.Exec("UPDATE odm_requirement_type SET code = ? WHERE id = ?", fmt.Sprintf("reqt_%d", row.ID), row.ID); err != nil {
			return fmt.Errorf("回填需求分类编码失败: %w", err)
		}
	}
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(requirementTypeV420),
		new(taskTypeV420),
		new(schemaDefinitionV420),
	); err != nil {
		return fmt.Errorf("同步分类 Schema 表失败: %w", err)
	}

	now := time.Now()
	for _, seed := range []taskTypeV420{
		{Code: "approval", Name: "审批任务", Description: "需要审批的任务；审批规则在后续任务中配置。", SortOrder: 10},
		{Code: "work", Name: "业务任务", Description: "普通业务行动项。", SortOrder: 20},
	} {
		exists, err := x.Table("odm_task_type").Where("code = ?", seed.Code).Exist()
		if err != nil {
			return fmt.Errorf("检查任务分类失败: %w", err)
		}
		if exists {
			continue
		}
		seed.Enabled = true
		seed.ApprovalTrigger = "none"
		seed.CreatedAt, seed.UpdatedAt = now, now
		if _, err := x.Insert(&seed); err != nil {
			return fmt.Errorf("写入任务分类 %s 失败: %w", seed.Code, err)
		}
	}
	return nil
}
