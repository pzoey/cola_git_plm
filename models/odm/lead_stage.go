// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
)

// LeadStage is an administrator-maintained lead business stage (v440,
// T01/T03). RequirementTypeCodes is a JSON array of the stable codes of the
// requirement categories a lead in this stage may start. Stages are not
// deleted; a stage no longer used is disabled.
type LeadStage struct {
	ID                   int64     `xorm:"pk autoincr"`
	Code                 string    `xorm:"VARCHAR(30) NOT NULL UNIQUE"`
	Name                 string    `xorm:"VARCHAR(100) NOT NULL"`
	SortOrder            int       `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Enabled              bool      `xorm:"NOT NULL DEFAULT true INDEX"`
	RequirementTypeCodes string    `xorm:"TEXT"`
	CreatedAt            time.Time `xorm:"created"`
	UpdatedAt            time.Time `xorm:"updated"`
}

func (LeadStage) TableName() string { return "odm_lead_stage" }

func init() { db.RegisterModel(new(LeadStage)) }

// RequirementTypeCodeList returns the stored category codes; an unreadable
// value is treated as no category.
func (s *LeadStage) RequirementTypeCodeList() []string {
	codes := make([]string, 0)
	if s == nil || strings.TrimSpace(s.RequirementTypeCodes) == "" {
		return codes
	}
	if err := json.Unmarshal([]byte(s.RequirementTypeCodes), &codes); err != nil {
		return []string{}
	}
	return codes
}

// AllowsRequirementType reports whether the stage may start the category.
func (s *LeadStage) AllowsRequirementType(code string) bool {
	code = strings.TrimSpace(code)
	if code == "" {
		return false
	}
	for _, item := range s.RequirementTypeCodeList() {
		if item == code {
			return true
		}
	}
	return false
}

// ListLeadStages returns the stages by sort order.
func ListLeadStages(ctx context.Context, enabledOnly bool) ([]*LeadStage, error) {
	items := make([]*LeadStage, 0)
	engine := db.GetEngine(ctx).Asc("sort_order", "id")
	if enabledOnly {
		engine = engine.Where("enabled = ?", true)
	}
	if err := engine.Find(&items); err != nil {
		return nil, fmt.Errorf("读取线索业务阶段失败: %w", err)
	}
	return items, nil
}

// HasEnabledLeadStages reports whether any stage is enabled.
func HasEnabledLeadStages(ctx context.Context) (bool, error) {
	has, err := db.GetEngine(ctx).Where("enabled = ?", true).Exist(new(LeadStage))
	if err != nil {
		return false, fmt.Errorf("读取线索业务阶段失败: %w", err)
	}
	return has, nil
}

// GetLeadStageByID returns one stage.
func GetLeadStageByID(ctx context.Context, id int64) (*LeadStage, error) {
	if id <= 0 {
		return nil, fmt.Errorf("线索业务阶段无效")
	}
	item := new(LeadStage)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("线索业务阶段不存在")
	}
	return item, nil
}

// GetLeadStageByCode returns the stage with the code, or nil.
func GetLeadStageByCode(ctx context.Context, code string) (*LeadStage, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, nil
	}
	item := new(LeadStage)
	has, err := db.GetEngine(ctx).Where("code = ?", code).Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取线索业务阶段失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// InsertLeadStage stores a new stage.
func InsertLeadStage(ctx context.Context, item *LeadStage) error {
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("保存线索业务阶段失败: %w", err)
	}
	return nil
}

// UpdateLeadStage updates the editable columns of a stage. The code is not
// changed after creation.
func UpdateLeadStage(ctx context.Context, item *LeadStage) error {
	if _, err := db.GetEngine(ctx).ID(item.ID).
		Cols("name", "sort_order", "enabled", "requirement_type_codes").
		Update(item); err != nil {
		return fmt.Errorf("保存线索业务阶段失败: %w", err)
	}
	return nil
}
