// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/models/db"
)

// OrgShareRule grants view access to the data owned by the members of
// SourceDepartmentID and all its sub-departments to the members of
// TargetDepartmentID and all its sub-departments (T33 ORG-04, D3). It is view
// only and cannot be granted further; a disabled rule stops applying at the
// next query because view scopes are computed per request.
type OrgShareRule struct {
	ID                 int64     `json:"id" xorm:"pk autoincr"`
	Name               string    `json:"name" xorm:"VARCHAR(100) NOT NULL"`
	SourceDepartmentID int64     `json:"source_department_id" xorm:"NOT NULL INDEX"`
	TargetDepartmentID int64     `json:"target_department_id" xorm:"NOT NULL INDEX"`
	Enabled            bool      `json:"enabled" xorm:"NOT NULL DEFAULT true INDEX"`
	Description        string    `json:"description" xorm:"VARCHAR(500) NOT NULL DEFAULT ''"`
	CreatedBy          int64     `json:"created_by" xorm:"NOT NULL DEFAULT 0"`
	UpdatedBy          int64     `json:"updated_by" xorm:"NOT NULL DEFAULT 0"`
	CreatedAt          time.Time `json:"created_at" xorm:"created"`
	UpdatedAt          time.Time `json:"updated_at" xorm:"updated"`
}

func (OrgShareRule) TableName() string { return "odm_org_share_rule" }

// OrgShareRuleObject is one business object (registered main object with an
// ownership declaration, not base data) covered by an OrgShareRule.
type OrgShareRuleObject struct {
	ID         int64  `json:"id" xorm:"pk autoincr"`
	RuleID     int64  `json:"rule_id" xorm:"NOT NULL UNIQUE(org_share_rule_object)"`
	ObjectCode string `json:"object_code" xorm:"VARCHAR(64) NOT NULL UNIQUE(org_share_rule_object) INDEX"`
}

func (OrgShareRuleObject) TableName() string { return "odm_org_share_rule_object" }

func init() {
	db.RegisterModel(new(OrgShareRule))
	db.RegisterModel(new(OrgShareRuleObject))
}
