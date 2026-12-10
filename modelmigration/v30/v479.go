// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type orgShareRuleV479 struct {
	ID                 int64     `xorm:"pk autoincr"`
	Name               string    `xorm:"VARCHAR(100) NOT NULL"`
	SourceDepartmentID int64     `xorm:"NOT NULL INDEX"`
	TargetDepartmentID int64     `xorm:"NOT NULL INDEX"`
	Enabled            bool      `xorm:"NOT NULL DEFAULT true INDEX"`
	Description        string    `xorm:"VARCHAR(500) NOT NULL DEFAULT ''"`
	CreatedBy          int64     `xorm:"NOT NULL DEFAULT 0"`
	UpdatedBy          int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt          time.Time `xorm:"created"`
	UpdatedAt          time.Time `xorm:"updated"`
}

func (orgShareRuleV479) TableName() string { return "odm_org_share_rule" }

type orgShareRuleObjectV479 struct {
	ID         int64  `xorm:"pk autoincr"`
	RuleID     int64  `xorm:"NOT NULL UNIQUE(org_share_rule_object)"`
	ObjectCode string `xorm:"VARCHAR(64) NOT NULL UNIQUE(org_share_rule_object) INDEX"`
}

func (orgShareRuleObjectV479) TableName() string { return "odm_org_share_rule_object" }

// AddODMOrgShareRules adds the organization share rules (T33 ORG-04): a
// source department subtree shares view access on selected business objects
// with a target department subtree.
func AddODMOrgShareRules(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(orgShareRuleV479), new(orgShareRuleObjectV479))
	return err
}
