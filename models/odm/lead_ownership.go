// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"

	"xorm.io/builder"
)

// Ownership queries of PRD/SDD §24.7: opportunity → lead → requirement →
// task. Each query works on one table with a WHERE condition, so the rows are
// naturally deduplicated by ID; the caller passes its data scope.

// LeadRequirementCond selects the requirements linked to one lead.
func LeadRequirementCond(leadID int64) builder.Cond {
	return builder.Expr("id IN (SELECT requirement_id FROM odm_requirement_lead WHERE lead_id = ?)", leadID)
}

// LeadTaskCond selects the tasks of the requirements linked to one lead, plus
// historical tasks recorded directly on the lead (lead_id).
func LeadTaskCond(leadID int64) builder.Cond {
	return builder.Or(
		builder.Expr("requirement_id IN (SELECT requirement_id FROM odm_requirement_lead WHERE lead_id = ?)", leadID),
		builder.Eq{"lead_id": leadID},
	)
}

// OpportunityTaskCond selects the tasks of the opportunity's requirements
// (see OpportunityRequirementCond), plus historical tasks recorded directly on
// the opportunity (project_id) or on one of its leads (lead_id).
func OpportunityTaskCond(projectID int64) builder.Cond {
	return builder.Or(
		builder.Expr("requirement_id IN (SELECT rl.requirement_id FROM odm_requirement_lead rl INNER JOIN odm_lead l ON l.id = rl.lead_id WHERE l.project_id = ?)", projectID),
		builder.Expr("requirement_id IN (SELECT id FROM odm_project_requirement WHERE project_id = ?)", projectID),
		builder.Eq{"project_id": projectID},
		builder.Expr("lead_id IN (SELECT id FROM odm_lead WHERE project_id = ?)", projectID),
	)
}

func normalizePage(page, pageSize int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	return page, pageSize
}

// ListRequirementsByCond returns one page of requirements matching cond and
// the optional data scope, newest first.
func ListRequirementsByCond(ctx context.Context, cond, scope builder.Cond, page, pageSize int) ([]*ProjectRequirement, int64, error) {
	page, pageSize = normalizePage(page, pageSize)
	if scope != nil {
		cond = builder.And(cond, scope)
	}
	total, err := db.GetEngine(ctx).Table("odm_project_requirement").Where(cond).Count(new(ProjectRequirement))
	if err != nil {
		return nil, 0, fmt.Errorf("统计需求失败: %w", err)
	}
	items := make([]*ProjectRequirement, 0)
	if err := db.GetEngine(ctx).Table("odm_project_requirement").Where(cond).
		Desc("updated_at").Desc("id").Limit(pageSize, (page-1)*pageSize).Find(&items); err != nil {
		return nil, 0, fmt.Errorf("查询需求失败: %w", err)
	}
	return items, total, nil
}

// ListAllRequirementsByCond returns every requirement matching cond and the
// optional data scope, newest first, without pagination.
func ListAllRequirementsByCond(ctx context.Context, cond, scope builder.Cond) ([]*ProjectRequirement, error) {
	if scope != nil {
		cond = builder.And(cond, scope)
	}
	items := make([]*ProjectRequirement, 0)
	if err := db.GetEngine(ctx).Table("odm_project_requirement").Where(cond).
		Desc("updated_at").Desc("id").Find(&items); err != nil {
		return nil, fmt.Errorf("查询需求失败: %w", err)
	}
	return items, nil
}

// CountRequirementsByCond counts requirements matching cond and the optional scope.
func CountRequirementsByCond(ctx context.Context, cond, scope builder.Cond) (int64, error) {
	if scope != nil {
		cond = builder.And(cond, scope)
	}
	total, err := db.GetEngine(ctx).Table("odm_project_requirement").Where(cond).Count(new(ProjectRequirement))
	if err != nil {
		return 0, fmt.Errorf("统计需求失败: %w", err)
	}
	return total, nil
}

// ListTasksByCond returns one page of tasks matching cond and the optional
// data scope, newest first.
func ListTasksByCond(ctx context.Context, cond, scope builder.Cond, page, pageSize int) ([]*ProjectTask, int64, error) {
	page, pageSize = normalizePage(page, pageSize)
	if scope != nil {
		cond = builder.And(cond, scope)
	}
	total, err := db.GetEngine(ctx).Table("odm_project_task").Where(cond).Count(new(ProjectTask))
	if err != nil {
		return nil, 0, fmt.Errorf("统计工作任务失败: %w", err)
	}
	items := make([]*ProjectTask, 0)
	if err := db.GetEngine(ctx).Table("odm_project_task").Where(cond).
		Desc("created_at").Desc("id").Limit(pageSize, (page-1)*pageSize).Find(&items); err != nil {
		return nil, 0, fmt.Errorf("查询工作任务失败: %w", err)
	}
	return items, total, nil
}

// CountTasksByCond counts tasks matching cond and the optional scope.
func CountTasksByCond(ctx context.Context, cond, scope builder.Cond) (int64, error) {
	if scope != nil {
		cond = builder.And(cond, scope)
	}
	total, err := db.GetEngine(ctx).Table("odm_project_task").Where(cond).Count(new(ProjectTask))
	if err != nil {
		return 0, fmt.Errorf("统计工作任务失败: %w", err)
	}
	return total, nil
}

// ListLeadIDsByRequirements returns the linked lead IDs of each requirement,
// in ascending lead ID order.
func ListLeadIDsByRequirements(ctx context.Context, requirementIDs []int64) (map[int64][]int64, error) {
	result := make(map[int64][]int64, len(requirementIDs))
	if len(requirementIDs) == 0 {
		return result, nil
	}
	rows := make([]*RequirementLead, 0)
	if err := db.GetEngine(ctx).In("requirement_id", requirementIDs).Asc("requirement_id", "lead_id").Find(&rows); err != nil {
		return nil, fmt.Errorf("查询需求归属线索失败: %w", err)
	}
	for _, row := range rows {
		result[row.RequirementID] = append(result[row.RequirementID], row.LeadID)
	}
	return result, nil
}

// GetLeadsByIDs loads leads by ID.
func GetLeadsByIDs(ctx context.Context, ids []int64) (map[int64]*Lead, error) {
	result := make(map[int64]*Lead, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	rows := make([]*Lead, 0)
	if err := db.GetEngine(ctx).In("id", ids).Find(&rows); err != nil {
		return nil, fmt.Errorf("读取线索失败: %w", err)
	}
	for _, row := range rows {
		result[row.ID] = row
	}
	return result, nil
}

// GetRequirementsByIDs loads requirements by ID.
func GetRequirementsByIDs(ctx context.Context, ids []int64) (map[int64]*ProjectRequirement, error) {
	result := make(map[int64]*ProjectRequirement, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	rows := make([]*ProjectRequirement, 0)
	if err := db.GetEngine(ctx).In("id", ids).Find(&rows); err != nil {
		return nil, fmt.Errorf("读取需求失败: %w", err)
	}
	for _, row := range rows {
		result[row.ID] = row
	}
	return result, nil
}

// LockRequirementForOwnership updates the requirement row inside the current
// transaction, so concurrent writers of its lead ownership are serialized.
func LockRequirementForOwnership(ctx context.Context, requirementID int64) error {
	if _, err := db.GetEngine(ctx).Exec("UPDATE odm_project_requirement SET id = id WHERE id = ?", requirementID); err != nil {
		return fmt.Errorf("锁定需求归属失败: %w", err)
	}
	return nil
}

// FilterIDsByScope returns which of ids match the data scope on table. A nil
// scope keeps every existing row.
func FilterIDsByScope(ctx context.Context, table string, ids []int64, scope builder.Cond) (map[int64]bool, error) {
	result := make(map[int64]bool, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	cond := builder.In("id", ids)
	if scope != nil {
		cond = builder.And(cond, scope)
	}
	found := make([]int64, 0, len(ids))
	if err := db.GetEngine(ctx).Table(table).Where(cond).Cols("id").Find(&found); err != nil {
		return nil, fmt.Errorf("校验数据权限失败: %w", err)
	}
	for _, id := range found {
		result[id] = true
	}
	return result, nil
}
