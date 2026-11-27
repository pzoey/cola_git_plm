// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

// RequirementLead links one requirement to one lead. Since PRD/SDD §24.7 a new
// requirement belongs to exactly one lead and a lead has many requirements;
// the service layer keeps that single ownership. Historical requirements may
// still have zero or several links: they are kept and listed for manual
// confirmation (docs/cola_plm_doc/演示闭环跟进与测试包/sql/12_lead_ownership_pending.sql).
type RequirementLead struct {
	ID            int64     `xorm:"pk autoincr"`
	RequirementID int64     `xorm:"NOT NULL INDEX UNIQUE(requirement_lead)"`
	LeadID        int64     `xorm:"NOT NULL INDEX UNIQUE(requirement_lead)"`
	CreatedBy     int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt     time.Time `xorm:"created"`
}

func (RequirementLead) TableName() string { return "odm_requirement_lead" }

func init() {
	db.RegisterModel(new(RequirementLead))
}

// GetRequirementLead returns the link, or nil when the pair is not linked.
func GetRequirementLead(ctx context.Context, requirementID, leadID int64) (*RequirementLead, error) {
	if requirementID <= 0 || leadID <= 0 {
		return nil, nil
	}
	item := new(RequirementLead)
	has, err := db.GetEngine(ctx).Where("requirement_id = ? AND lead_id = ?", requirementID, leadID).Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取需求线索关联失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// InsertRequirementLead stores a new link. Callers check for an existing link
// first; the unique key (requirement_id, lead_id) rejects concurrent duplicates.
func InsertRequirementLead(ctx context.Context, requirementID, leadID, doerID int64) (*RequirementLead, error) {
	if requirementID <= 0 || leadID <= 0 {
		return nil, fmt.Errorf("需求或线索参数无效")
	}
	item := &RequirementLead{RequirementID: requirementID, LeadID: leadID, CreatedBy: doerID}
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return nil, fmt.Errorf("保存需求线索关联失败: %w", err)
	}
	return item, nil
}

// DeleteRequirementLead removes one link and reports whether a row was removed.
func DeleteRequirementLead(ctx context.Context, requirementID, leadID int64) (bool, error) {
	affected, err := db.GetEngine(ctx).Where("requirement_id = ? AND lead_id = ?", requirementID, leadID).Delete(new(RequirementLead))
	if err != nil {
		return false, fmt.Errorf("解除需求线索关联失败: %w", err)
	}
	return affected > 0, nil
}

// DeleteRequirementLeadsByLead removes all links of a lead, used when the lead
// itself is deleted.
func DeleteRequirementLeadsByLead(ctx context.Context, leadID int64) error {
	if leadID <= 0 {
		return nil
	}
	if _, err := db.GetEngine(ctx).Where("lead_id = ?", leadID).Delete(new(RequirementLead)); err != nil {
		return fmt.Errorf("删除线索的需求关联失败: %w", err)
	}
	return nil
}

// ListRequirementsByLead returns the requirements linked to a lead, newest link first.
func ListRequirementsByLead(ctx context.Context, leadID int64) ([]*ProjectRequirement, error) {
	items := make([]*ProjectRequirement, 0)
	if leadID <= 0 {
		return items, nil
	}
	err := db.GetEngine(ctx).Table("odm_project_requirement").
		Where("id IN (SELECT requirement_id FROM odm_requirement_lead WHERE lead_id = ?)", leadID).
		Desc("updated_at").Desc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询线索关联需求失败: %w", err)
	}
	return items, nil
}

// ListRequirementIDsByLead returns the linked requirement IDs of a lead in ascending order.
func ListRequirementIDsByLead(ctx context.Context, leadID int64) ([]int64, error) {
	ids := make([]int64, 0)
	if leadID <= 0 {
		return ids, nil
	}
	if err := db.GetEngine(ctx).Table("odm_requirement_lead").Where("lead_id = ?", leadID).
		Asc("requirement_id").Cols("requirement_id").Find(&ids); err != nil {
		return nil, fmt.Errorf("查询线索关联需求失败: %w", err)
	}
	return ids, nil
}

// ListLeadIDsByRequirement returns the linked lead IDs of a requirement in ascending order.
func ListLeadIDsByRequirement(ctx context.Context, requirementID int64) ([]int64, error) {
	ids := make([]int64, 0)
	if requirementID <= 0 {
		return ids, nil
	}
	if err := db.GetEngine(ctx).Table("odm_requirement_lead").Where("requirement_id = ?", requirementID).
		Asc("lead_id").Cols("lead_id").Find(&ids); err != nil {
		return nil, fmt.Errorf("查询需求关联线索失败: %w", err)
	}
	return ids, nil
}
