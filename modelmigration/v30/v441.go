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

// dingTalkDeptProvisionV441 is one department's account-provisioning rule.
// New table only; existing departments are not backfilled.
type dingTalkDeptProvisionV441 struct {
	ID                 int64     `xorm:"pk autoincr"`
	DepartmentID       int64     `xorm:"NOT NULL UNIQUE"`
	IncludeDescendants bool      `xorm:"NOT NULL DEFAULT false"`
	AutoEnabled        bool      `xorm:"NOT NULL DEFAULT false"`
	UpdatedBy          int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt          time.Time `xorm:"created"`
	UpdatedAt          time.Time `xorm:"updated"`
}

func (dingTalkDeptProvisionV441) TableName() string { return "odm_dingtalk_dept_provision" }

type dingTalkDeptProvisionRoleV441 struct {
	ID        int64     `xorm:"pk autoincr"`
	RuleID    int64     `xorm:"NOT NULL UNIQUE(dingtalk_dept_provision_role)"`
	RoleID    int64     `xorm:"NOT NULL UNIQUE(dingtalk_dept_provision_role) INDEX"`
	CreatedAt time.Time `xorm:"created"`
}

func (dingTalkDeptProvisionRoleV441) TableName() string { return "odm_dingtalk_dept_provision_role" }

// AddODMDingTalkDeptProvision creates the department provisioning rule tables.
// Existing departments and directory records are not backfilled.
func AddODMDingTalkDeptProvision(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(dingTalkDeptProvisionV441)); err != nil {
		return fmt.Errorf("创建钉钉部门开通规则表失败: %w", err)
	}
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(dingTalkDeptProvisionRoleV441)); err != nil {
		return fmt.Errorf("创建钉钉部门开通规则角色表失败: %w", err)
	}
	return nil
}
