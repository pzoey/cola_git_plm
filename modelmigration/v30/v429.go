// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

// projectTaskInquiryV429 links a material inquiry task to its inquiry.
type projectTaskInquiryV429 struct {
	ID                int64 `xorm:"pk autoincr"`
	MaterialInquiryID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
}

func (projectTaskInquiryV429) TableName() string { return "odm_project_task" }

// materialInquiryEffectiveV429 records the quote chosen as the effective
// unit price of an inquiry.
type materialInquiryEffectiveV429 struct {
	ID               int64 `xorm:"pk autoincr"`
	EffectiveQuoteID int64 `xorm:"NOT NULL DEFAULT 0"`
}

func (materialInquiryEffectiveV429) TableName() string { return "odm_material_inquiry" }

// AddODMTaskMaterialInquiry adds odm_project_task.material_inquiry_id (T09: a
// material inquiry task only references the material's inquiry; several
// requirements' tasks may reference the same inquiry) and
// odm_material_inquiry.effective_quote_id (the quote revision chosen as the
// effective unit price). New columns only; existing rows keep 0.
func AddODMTaskMaterialInquiry(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(projectTaskInquiryV429)); err != nil {
		return fmt.Errorf("同步任务关联询价单列失败: %w", err)
	}
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(materialInquiryEffectiveV429)); err != nil {
		return fmt.Errorf("同步询价单有效报价列失败: %w", err)
	}
	return nil
}
