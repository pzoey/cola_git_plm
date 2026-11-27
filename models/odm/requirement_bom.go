// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

// RequirementBOM is one explicitly chosen BOM line to be quoted for a
// requirement (T09, SDD §26.8 item 5). The lines are chosen at the create
// entry from the configuration versions of the lead's product and saved with
// the requirement; template generation groups them by material and creates
// one inquiry task per material. Version and
// material are snapshots so a task stays traceable after the formal BOM line
// is changed or removed by a later engineering commit.
type RequirementBOM struct {
	ID               int64     `xorm:"pk autoincr"`
	RequirementID    int64     `xorm:"NOT NULL INDEX UNIQUE(requirement_bom)"`
	BomID            int64     `xorm:"'bom_id' NOT NULL INDEX UNIQUE(requirement_bom)"`
	ProductVersionID int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	MaterialID       int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Quantity         string    `xorm:"VARCHAR(40)"`
	Unit             string    `xorm:"VARCHAR(30)"`
	CreatedBy        int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt        time.Time `xorm:"created"`
}

func (RequirementBOM) TableName() string { return "odm_requirement_bom" }

func init() {
	db.RegisterModel(new(RequirementBOM))
}

// InsertRequirementBOM stores one chosen line. The unique key
// (requirement_id, bom_id) rejects a duplicate line.
func InsertRequirementBOM(ctx context.Context, item *RequirementBOM) error {
	if item == nil || item.RequirementID <= 0 || item.BomID <= 0 {
		return fmt.Errorf("需求或 BOM 明细参数无效")
	}
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("保存待询价 BOM 明细失败: %w", err)
	}
	return nil
}

// ListRequirementBOMs returns the chosen lines of a requirement by ID.
func ListRequirementBOMs(ctx context.Context, requirementID int64) ([]*RequirementBOM, error) {
	items := make([]*RequirementBOM, 0)
	if requirementID <= 0 {
		return items, nil
	}
	if err := db.GetEngine(ctx).Where("requirement_id = ?", requirementID).Asc("id").Find(&items); err != nil {
		return nil, fmt.Errorf("读取待询价 BOM 明细失败: %w", err)
	}
	return items, nil
}

// GetRequirementBOM returns the chosen line of a requirement, or nil.
func GetRequirementBOM(ctx context.Context, requirementID, bomID int64) (*RequirementBOM, error) {
	if requirementID <= 0 || bomID <= 0 {
		return nil, nil
	}
	item := new(RequirementBOM)
	has, err := db.GetEngine(ctx).Where("requirement_id = ? AND bom_id = ?", requirementID, bomID).Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取待询价 BOM 明细失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// GetRequirementBOMSnapshot returns any saved snapshot of the BOM line, or
// nil. It names a line that was removed from the formal BOM.
func GetRequirementBOMSnapshot(ctx context.Context, bomID int64) (*RequirementBOM, error) {
	if bomID <= 0 {
		return nil, nil
	}
	item := new(RequirementBOM)
	has, err := db.GetEngine(ctx).Where("bom_id = ?", bomID).Asc("id").Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取待询价 BOM 明细失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// ListRequirementBOMsByMaterial returns the chosen lines of one material in
// a requirement, ordered by BOM line ID.
func ListRequirementBOMsByMaterial(ctx context.Context, requirementID, materialID int64) ([]*RequirementBOM, error) {
	items := make([]*RequirementBOM, 0)
	if requirementID <= 0 || materialID <= 0 {
		return items, nil
	}
	if err := db.GetEngine(ctx).Where("requirement_id = ? AND material_id = ?", requirementID, materialID).Asc("bom_id").Find(&items); err != nil {
		return nil, fmt.Errorf("读取待询价 BOM 明细失败: %w", err)
	}
	return items, nil
}

// InquiryTaskSourceObject is the source_object of a material inquiry task:
// tasks split by requirement.bom are generated per material (T09), so the
// source is the material and source_id is the material ID.
const InquiryTaskSourceObject = "material"

// FindActiveMaterialInquiryTasks returns, per material, the oldest material
// inquiry task that is still open (not completed, cancelled or rejected).
func FindActiveMaterialInquiryTasks(ctx context.Context, materialIDs []int64) (map[int64]*ProjectTask, error) {
	result := make(map[int64]*ProjectTask, len(materialIDs))
	if len(materialIDs) == 0 {
		return result, nil
	}
	items := make([]*ProjectTask, 0)
	err := db.GetEngine(ctx).
		Where("source_object = ?", InquiryTaskSourceObject).
		In("source_id", materialIDs).
		NotIn("task_status", ProjectTaskStatusCompleted, ProjectTaskStatusCancelled, ProjectTaskStatusRejected).
		Asc("id").
		Find(&items)
	if err != nil {
		return nil, fmt.Errorf("读取物料询价任务失败: %w", err)
	}
	for _, item := range items {
		if _, ok := result[item.SourceID]; !ok {
			result[item.SourceID] = item
		}
	}
	return result, nil
}

// FindProcessingMaterialInquiries returns, per material, the oldest legacy
// standalone inquiry whose status is still processing (询价中).
func FindProcessingMaterialInquiries(ctx context.Context, materialIDs []int64) (map[int64]*MaterialInquiry, error) {
	result := make(map[int64]*MaterialInquiry, len(materialIDs))
	if len(materialIDs) == 0 {
		return result, nil
	}
	items := make([]*MaterialInquiry, 0)
	err := db.GetEngine(ctx).
		Where("status = ?", MaterialInquiryProcessing).
		In("material_id", materialIDs).
		Asc("id").
		Find(&items)
	if err != nil {
		return nil, fmt.Errorf("读取物料询价单失败: %w", err)
	}
	for _, item := range items {
		if _, ok := result[item.MaterialID]; !ok {
			result[item.MaterialID] = item
		}
	}
	return result, nil
}

// GetMaterialsByIDs returns the materials with the IDs, keyed by ID.
func GetMaterialsByIDs(ctx context.Context, ids []int64) (map[int64]*Material, error) {
	result := make(map[int64]*Material, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	items := make([]*Material, 0, len(ids))
	if err := db.GetEngine(ctx).In("id", ids).Find(&items); err != nil {
		return nil, fmt.Errorf("读取物料失败: %w", err)
	}
	for _, item := range items {
		result[item.ID] = item
	}
	return result, nil
}
