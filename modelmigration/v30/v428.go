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

// requirementBOMV428 is the explicitly chosen BOM lines of a requirement.
type requirementBOMV428 struct {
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

func (requirementBOMV428) TableName() string { return "odm_requirement_bom" }

// AddODMRequirementBOM creates odm_requirement_bom (T09): the BOM lines to be
// quoted that were chosen when a requirement was registered from its lead.
// Template generation creates one task per line (source_object = "bom").
// New table only; no existing data is changed.
func AddODMRequirementBOM(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(requirementBOMV428)); err != nil {
		return fmt.Errorf("创建需求待询价 BOM 明细表失败: %w", err)
	}
	return nil
}
