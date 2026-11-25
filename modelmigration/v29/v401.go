// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type leadV401 struct {
	ID                int64      `xorm:"pk autoincr"`
	LeadCode          string     `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Name              string     `xorm:"VARCHAR(255) NOT NULL"`
	CustomerID        int64      `xorm:"NOT NULL INDEX"`
	RequirementID     int64      `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProjectID         int64      `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProductVersionID  int64      `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SalesExpectation  string     `xorm:"TEXT"`
	TargetQuantity    int        `xorm:"NOT NULL DEFAULT 0"`
	ExpectedAmountFen int64      `xorm:"NOT NULL DEFAULT 0"`
	ExpectedCloseAt   *time.Time `xorm:"DATETIME"`
	OwnerID           int64      `xorm:"NOT NULL INDEX"`
	Status            string     `xorm:"VARCHAR(30) NOT NULL INDEX"`
	CreatedBy         int64      `xorm:"NOT NULL INDEX"`
	CreatedAt         time.Time  `xorm:"created"`
	UpdatedAt         time.Time  `xorm:"updated"`
}

func (leadV401) TableName() string { return "odm_lead" }

type leadFollowupV401 struct {
	ID           int64     `xorm:"pk autoincr"`
	LeadID       int64     `xorm:"NOT NULL INDEX"`
	Content      string    `xorm:"TEXT NOT NULL"`
	NextStep     string    `xorm:"TEXT"`
	StatusBefore string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	StatusAfter  string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	CreatedBy    int64     `xorm:"NOT NULL INDEX"`
	CreatedAt    time.Time `xorm:"created"`
}

func (leadFollowupV401) TableName() string { return "odm_lead_followup" }

type requirementSourceV401 struct {
	ID                  int64  `xorm:"pk autoincr"`
	SourceType          string `xorm:"VARCHAR(30) NOT NULL DEFAULT 'manual' INDEX"`
	SourceMailMessageID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SourceNote          string `xorm:"VARCHAR(500)"`
}

func (requirementSourceV401) TableName() string { return "odm_project_requirement" }

type requirementFollowupSourceV401 struct {
	ID                  int64 `xorm:"pk autoincr"`
	SourceMailMessageID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
}

func (requirementFollowupSourceV401) TableName() string { return "odm_requirement_followup" }

type projectTaskLeadV401 struct {
	ID     int64 `xorm:"pk autoincr"`
	LeadID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
}

func (projectTaskLeadV401) TableName() string { return "odm_project_task" }

// AddODMSalesLeadsAndSourceLinks introduces the sales lead aggregate and
// incremental source / association columns used by mail conversion and tasks.
func AddODMSalesLeadsAndSourceLinks(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(leadV401),
		new(leadFollowupV401),
		new(requirementSourceV401),
		new(requirementFollowupSourceV401),
		new(projectTaskLeadV401),
	); err != nil {
		return fmt.Errorf("同步线索及来源字段失败: %w", err)
	}
	if _, err := x.Exec("UPDATE odm_project_requirement SET source_type = 'manual' WHERE source_type IS NULL OR source_type = ''"); err != nil {
		return fmt.Errorf("回填需求来源失败: %w", err)
	}
	if _, err := x.Exec("UPDATE odm_project_stage SET description = '机会点业务闭环结束。' WHERE code = 'closed' AND description = '项目业务闭环结束。'"); err != nil {
		return fmt.Errorf("更新机会点阶段说明失败: %w", err)
	}
	return nil
}
