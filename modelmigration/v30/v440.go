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

type leadStageV440 struct {
	ID                   int64     `xorm:"pk autoincr"`
	Code                 string    `xorm:"VARCHAR(30) NOT NULL UNIQUE"`
	Name                 string    `xorm:"VARCHAR(100) NOT NULL"`
	SortOrder            int       `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Enabled              bool      `xorm:"NOT NULL DEFAULT true INDEX"`
	RequirementTypeCodes string    `xorm:"TEXT"`
	CreatedAt            time.Time `xorm:"created"`
	UpdatedAt            time.Time `xorm:"updated"`
}

func (leadStageV440) TableName() string { return "odm_lead_stage" }

type leadBusinessStageV440 struct {
	ID            int64  `xorm:"pk autoincr"`
	BusinessStage string `xorm:"VARCHAR(30) NOT NULL DEFAULT '' INDEX"`
}

func (leadBusinessStageV440) TableName() string { return "odm_lead" }

// AddODMLeadStage adds the administrator-maintained lead business stages
// (odm_lead_stage, with the requirement category codes each stage may
// start) and odm_lead.business_stage (T01/T03). New table and column only:
// no stage rows are preset and existing leads keep an empty stage.
func AddODMLeadStage(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(leadStageV440)); err != nil {
		return fmt.Errorf("同步线索业务阶段表失败: %w", err)
	}
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(leadBusinessStageV440)); err != nil {
		return fmt.Errorf("同步线索业务阶段列失败: %w", err)
	}
	return nil
}
