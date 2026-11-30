// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

// DingTalkDeptProvision is the account-provisioning rule of one department.
// AutoEnabled defaults to false: automatic opening only runs after an
// administrator turns the switch on for that department.
type DingTalkDeptProvision struct {
	ID                 int64     `xorm:"pk autoincr"`
	DepartmentID       int64     `xorm:"NOT NULL UNIQUE"`
	IncludeDescendants bool      `xorm:"NOT NULL DEFAULT false"`
	AutoEnabled        bool      `xorm:"NOT NULL DEFAULT false"`
	UpdatedBy          int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt          time.Time `xorm:"created"`
	UpdatedAt          time.Time `xorm:"updated"`
}

func (DingTalkDeptProvision) TableName() string { return "odm_dingtalk_dept_provision" }

// DingTalkDeptProvisionRole is one default role of a department rule.
type DingTalkDeptProvisionRole struct {
	ID        int64     `xorm:"pk autoincr"`
	RuleID    int64     `xorm:"NOT NULL UNIQUE(dingtalk_dept_provision_role)"`
	RoleID    int64     `xorm:"NOT NULL UNIQUE(dingtalk_dept_provision_role) INDEX"`
	CreatedAt time.Time `xorm:"created"`
}

func (DingTalkDeptProvisionRole) TableName() string { return "odm_dingtalk_dept_provision_role" }

func init() {
	db.RegisterModel(new(DingTalkDeptProvision))
	db.RegisterModel(new(DingTalkDeptProvisionRole))
}

func GetDingTalkDeptProvisionByID(ctx context.Context, id int64) (*DingTalkDeptProvision, error) {
	if id <= 0 {
		return nil, fmt.Errorf("开通规则无效")
	}
	row := new(DingTalkDeptProvision)
	has, err := db.GetEngine(ctx).ID(id).Get(row)
	if err != nil {
		return nil, fmt.Errorf("读取部门开通规则失败：%w", err)
	}
	if !has {
		return nil, fmt.Errorf("开通规则不存在")
	}
	return row, nil
}

func GetDingTalkDeptProvisionByDepartment(ctx context.Context, departmentID int64) (*DingTalkDeptProvision, error) {
	if departmentID <= 0 {
		return nil, nil
	}
	row := new(DingTalkDeptProvision)
	has, err := db.GetEngine(ctx).Where("department_id = ?", departmentID).Get(row)
	if err != nil {
		return nil, fmt.Errorf("读取部门开通规则失败：%w", err)
	}
	if !has {
		return nil, nil
	}
	return row, nil
}

// ListAutoEnabledDingTalkDeptProvisions returns rules whose automatic opening is on.
func ListAutoEnabledDingTalkDeptProvisions(ctx context.Context) ([]*DingTalkDeptProvision, error) {
	items := make([]*DingTalkDeptProvision, 0)
	err := db.GetEngine(ctx).Where("auto_enabled = ?", true).Asc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询已启用自动开通的部门规则失败：%w", err)
	}
	return items, nil
}

func ListDingTalkDeptProvisionRoleIDs(ctx context.Context, ruleID int64) ([]int64, error) {
	if ruleID <= 0 {
		return nil, nil
	}
	ids := make([]int64, 0)
	err := db.GetEngine(ctx).Table("odm_dingtalk_dept_provision_role").
		Where("rule_id = ?", ruleID).
		Asc("id").
		Cols("role_id").
		Find(&ids)
	if err != nil {
		return nil, fmt.Errorf("查询部门开通默认角色失败：%w", err)
	}
	return ids, nil
}

// UpsertDingTalkDeptProvision inserts or updates one department rule and
// replaces its default role list. roleIDs may be empty.
func UpsertDingTalkDeptProvision(ctx context.Context, rule *DingTalkDeptProvision, roleIDs []int64) error {
	if rule == nil || rule.DepartmentID <= 0 {
		return fmt.Errorf("部门无效")
	}
	now := time.Now()
	if rule.ID > 0 {
		rule.UpdatedAt = now
		if _, err := db.GetEngine(ctx).ID(rule.ID).
			Cols("include_descendants", "auto_enabled", "updated_by", "updated_at").
			Update(rule); err != nil {
			return fmt.Errorf("更新部门开通规则失败：%w", err)
		}
	} else {
		if err := db.Insert(ctx, rule); err != nil {
			return fmt.Errorf("保存部门开通规则失败：%w", err)
		}
	}
	if _, err := db.GetEngine(ctx).Where("rule_id = ?", rule.ID).Delete(new(DingTalkDeptProvisionRole)); err != nil {
		return fmt.Errorf("更新部门开通默认角色失败：%w", err)
	}
	for _, roleID := range roleIDs {
		if roleID <= 0 {
			continue
		}
		row := &DingTalkDeptProvisionRole{RuleID: rule.ID, RoleID: roleID, CreatedAt: now}
		if err := db.Insert(ctx, row); err != nil {
			return fmt.Errorf("保存部门开通默认角色失败：%w", err)
		}
	}
	return nil
}
