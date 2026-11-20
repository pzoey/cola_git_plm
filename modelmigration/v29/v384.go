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

type projectRequirementV384 struct {
	ID int64 `xorm:"pk autoincr"`
	RequirementCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	CustomerID int64 `xorm:"NOT NULL INDEX"`
	ProjectID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProductVersionID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Title string `xorm:"VARCHAR(255) NOT NULL"`
	Description string `xorm:"TEXT"`
	ExpectedResult string `xorm:"TEXT"`
	AcceptanceCriteria string `xorm:"TEXT"`
	RequirementType string `xorm:"VARCHAR(100) INDEX"`
	OwnerID int64 `xorm:"NOT NULL INDEX"`
	Status string `xorm:"VARCHAR(30) NOT NULL INDEX"`
	InternalReviewStatus string `xorm:"VARCHAR(30) NOT NULL DEFAULT 'not_started'"`
	CustomerConfirmStatus string `xorm:"VARCHAR(30) NOT NULL DEFAULT 'unconfirmed'"`
	CreatedBy int64 `xorm:"NOT NULL INDEX"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}
func (projectRequirementV384) TableName() string { return "odm_project_requirement" }

type requirementFollowupV384 struct {
	ID int64 `xorm:"pk autoincr"`
	RequirementID int64 `xorm:"NOT NULL INDEX"`
	ContactedAt time.Time `xorm:"DATETIME"`
	ContactPerson string `xorm:"VARCHAR(255)"`
	Content string `xorm:"TEXT NOT NULL"`
	NextStep string `xorm:"TEXT"`
	CreatedBy int64 `xorm:"NOT NULL INDEX"`
	CreatedAt int64 `xorm:"created"`
}
func (requirementFollowupV384) TableName() string { return "odm_requirement_followup" }

type requirementConfirmationV384 struct {
	ID int64 `xorm:"pk autoincr"`
	RequirementID int64 `xorm:"NOT NULL INDEX"`
	ConfirmationType string `xorm:"VARCHAR(30) NOT NULL INDEX"`
	Conclusion string `xorm:"VARCHAR(30) NOT NULL"`
	Snapshot string `xorm:"TEXT"`
	Evidence string `xorm:"TEXT"`
	Remark string `xorm:"TEXT"`
	ConfirmedBy int64 `xorm:"NOT NULL INDEX"`
	ConfirmedAt time.Time `xorm:"DATETIME"`
	CreatedAt int64 `xorm:"created"`
}
func (requirementConfirmationV384) TableName() string { return "odm_requirement_confirmation" }

// AddODMRequirementLibrary creates the internal Requirement aggregate.
// The external portal mapping table is intentionally untouched.
func AddODMRequirementLibrary(_ context.Context, x base.EngineMigration) error {
	if exists, err := x.IsTableExist("odm_project_requirement"); err != nil {
		return fmt.Errorf("检查内部需求表失败: %w", err)
	} else if exists {
		return fmt.Errorf("odm_project_requirement 已存在但当前 Model 未纳入兼容盘点，拒绝覆盖")
	}
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(projectRequirementV384), new(requirementFollowupV384), new(requirementConfirmationV384)); err != nil {
		return fmt.Errorf("创建内部需求库表失败: %w", err)
	}
	return nil
}
