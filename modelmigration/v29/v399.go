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

type projectV399 struct {
	ID                int64 `xorm:"pk autoincr"`
	CustomerConfirmed bool  `xorm:"NOT NULL DEFAULT false"`
}

func (projectV399) TableName() string { return "odm_project" }

type projectStageV399 struct {
	ID          int64     `xorm:"pk autoincr"`
	Code        string    `xorm:"VARCHAR(30) NOT NULL UNIQUE"`
	Name        string    `xorm:"VARCHAR(100) NOT NULL"`
	Description string    `xorm:"TEXT"`
	SortOrder   int       `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Enabled     bool      `xorm:"NOT NULL DEFAULT true INDEX"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (projectStageV399) TableName() string { return "odm_project_stage" }

type projectStageConditionV399 struct {
	ID        int64     `xorm:"pk autoincr"`
	StageID   int64     `xorm:"NOT NULL INDEX"`
	FieldKey  string    `xorm:"VARCHAR(64) NOT NULL"`
	Operator  string    `xorm:"VARCHAR(16) NOT NULL"`
	Value     string    `xorm:"VARCHAR(64) NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (projectStageConditionV399) TableName() string { return "odm_project_stage_condition" }

type projectStageAdvanceFieldV399 struct {
	ID        int64     `xorm:"pk autoincr"`
	StageID   int64     `xorm:"NOT NULL INDEX"`
	FieldKey  string    `xorm:"VARCHAR(64) NOT NULL"`
	Required  bool      `xorm:"NOT NULL DEFAULT false"`
	HelpText  string    `xorm:"VARCHAR(500)"`
	SortOrder int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (projectStageAdvanceFieldV399) TableName() string { return "odm_project_stage_advance_field" }

type projectAttachmentV399 struct {
	ID         int64     `xorm:"pk autoincr"`
	ProjectID  int64     `xorm:"NOT NULL INDEX"`
	UUID       string    `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	Name       string    `xorm:"VARCHAR(255) NOT NULL"`
	Size       int64     `xorm:"NOT NULL"`
	UploaderID int64     `xorm:"NOT NULL INDEX"`
	CreatedAt  time.Time `xorm:"created"`
}

func (projectAttachmentV399) TableName() string { return "odm_project_attachment" }

type stageSeedV399 struct {
	Code, Name, Description string
	SortOrder               int
}

func seedProjectStagesV399(x base.EngineMigration) error {
	seeds := []stageSeedV399{
		{"demand", "客户需求", "收集并确认客户需求。", 10},
		{"assessment", "评估评审", "评估可行性并完成内部评审。", 20},
		{"intention", "确定意向", "与客户确认合作意向。", 30},
		{"prototyping", "设计打样", "完成设计打样与样品确认。", 40},
		{"ordering", "正式下单", "客户正式下单并确认订单信息。", 50},
		{"delivery", "完工出货", "完成生产并交付出货。", 60},
		{"collection", "财务收款", "完成合同约定的收款。", 70},
		{"closed", "业务结束", "项目业务闭环结束。", 80},
	}
	for _, seed := range seeds {
		has, err := x.Where("code = ?", seed.Code).Exist(new(projectStageV399))
		if err != nil {
			return fmt.Errorf("check project stage %s: %w", seed.Code, err)
		}
		if has {
			continue
		}
		item := &projectStageV399{
			Code:        seed.Code,
			Name:        seed.Name,
			Description: seed.Description,
			SortOrder:   seed.SortOrder,
			Enabled:     true,
		}
		if _, err := x.Insert(item); err != nil {
			return fmt.Errorf("seed project stage %s: %w", seed.Code, err)
		}
	}
	return nil
}

func AddProjectStageConfigAndAttachments(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(projectV399),
		new(projectStageV399),
		new(projectStageConditionV399),
		new(projectStageAdvanceFieldV399),
		new(projectAttachmentV399),
	); err != nil {
		return err
	}
	return seedProjectStagesV399(x)
}
