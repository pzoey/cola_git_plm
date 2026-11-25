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

// approvalBusinessObjectV411 adds the capability switches to the registry and
// the single is_approved flag to every object that can be created under an
// approval flow. Existing rows are backfilled to true so the migration never
// hides data that was created before approvals existed.
type approvalBusinessObjectV411 struct {
	ID int64 `xorm:"pk autoincr"`

	// SupportsApproval marks objects whose create action may run through an
	// approval flow. SupportsChangeHistory marks objects with field-level
	// change records.
	SupportsApproval      bool `xorm:"NOT NULL DEFAULT false"`
	SupportsChangeHistory bool `xorm:"NOT NULL DEFAULT false"`

	UpdatedAt time.Time `xorm:"updated"`
}

func (approvalBusinessObjectV411) TableName() string { return "odm_business_object" }

// Each struct below only declares the columns this migration owns; xorm sync
// adds them and leaves every other column of the table untouched.
type approvedCustomerV411 struct {
	ID         int64 `xorm:"pk autoincr"`
	IsApproved bool  `xorm:"NOT NULL DEFAULT true INDEX(odm_customer_approved)"`
}

func (approvedCustomerV411) TableName() string { return "odm_customer" }

type approvedBrandV411 struct {
	ID         int64 `xorm:"pk autoincr"`
	IsApproved bool  `xorm:"NOT NULL DEFAULT true INDEX(odm_brand_approved)"`
}

func (approvedBrandV411) TableName() string { return "odm_brand" }

type approvedLeadV411 struct {
	ID         int64 `xorm:"pk autoincr"`
	IsApproved bool  `xorm:"NOT NULL DEFAULT true INDEX(odm_lead_approved)"`
}

func (approvedLeadV411) TableName() string { return "odm_lead" }

type approvedProjectV411 struct {
	ID         int64 `xorm:"pk autoincr"`
	IsApproved bool  `xorm:"NOT NULL DEFAULT true INDEX(odm_project_approved)"`
}

func (approvedProjectV411) TableName() string { return "odm_project" }

type approvedRequirementV411 struct {
	ID         int64 `xorm:"pk autoincr"`
	IsApproved bool  `xorm:"NOT NULL DEFAULT true INDEX(odm_requirement_approved)"`
}

func (approvedRequirementV411) TableName() string { return "odm_project_requirement" }

type approvedProjectTaskV411 struct {
	ID         int64 `xorm:"pk autoincr"`
	IsApproved bool  `xorm:"NOT NULL DEFAULT true INDEX(odm_project_task_approved)"`
}

func (approvedProjectTaskV411) TableName() string { return "odm_project_task" }

type approvedMaterialV411 struct {
	ID         int64 `xorm:"pk autoincr"`
	IsApproved bool  `xorm:"NOT NULL DEFAULT true INDEX(odm_material_approved)"`
}

func (approvedMaterialV411) TableName() string { return "odm_material" }

type approvedMaterialInquiryV411 struct {
	ID         int64 `xorm:"pk autoincr"`
	IsApproved bool  `xorm:"NOT NULL DEFAULT true INDEX(odm_material_inquiry_approved)"`
}

func (approvedMaterialInquiryV411) TableName() string { return "odm_material_inquiry" }

type approvedSupplierV411 struct {
	ID         int64 `xorm:"pk autoincr"`
	IsApproved bool  `xorm:"NOT NULL DEFAULT true INDEX(odm_supplier_approved)"`
}

func (approvedSupplierV411) TableName() string { return "odm_supplier" }

type approvedProductReleaseV411 struct {
	ID         int64 `xorm:"pk autoincr"`
	IsApproved bool  `xorm:"NOT NULL DEFAULT true INDEX(odm_product_release_approved)"`
}

func (approvedProductReleaseV411) TableName() string { return "odm_product_release" }

// approvalBackfillV411 lists the tables whose is_approved column is backfilled.
var approvalBackfillV411 = []string{
	"odm_customer",
	"odm_brand",
	"odm_lead",
	"odm_project",
	"odm_project_requirement",
	"odm_project_task",
	"odm_material",
	"odm_material_inquiry",
	"odm_supplier",
	"odm_product_release",
}

// AddODMApprovalBusinessFlags adds the approval capability switch, the change
// history switch and the is_approved column, and backfills existing rows.
func AddODMApprovalBusinessFlags(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(approvalBusinessObjectV411),
		new(approvedCustomerV411),
		new(approvedBrandV411),
		new(approvedLeadV411),
		new(approvedProjectV411),
		new(approvedRequirementV411),
		new(approvedProjectTaskV411),
		new(approvedMaterialV411),
		new(approvedMaterialInquiryV411),
		new(approvedSupplierV411),
		new(approvedProductReleaseV411),
	); err != nil {
		return fmt.Errorf("同步审批能力字段失败: %w", err)
	}

	for _, table := range approvalBackfillV411 {
		if _, err := x.Exec("UPDATE "+table+" SET is_approved = ? WHERE is_approved IS NULL", true); err != nil {
			return fmt.Errorf("回填 %s 的审批状态失败: %w", table, err)
		}
	}
	return nil
}
