// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// userOrgLocalFieldsV446 keeps supervisor, employment status, job number,
// title and mobile as PLM-maintained account fields. DingTalk synchronization
// only provides reference values and respects the override flags.
type userOrgLocalFieldsV446 struct {
	ID int64 `xorm:"pk autoincr"`

	SupervisorOverride bool   `xorm:"NOT NULL DEFAULT false"`
	EmploymentOverride bool   `xorm:"NOT NULL DEFAULT false"`
	JobNumber          string `xorm:"VARCHAR(128) NOT NULL DEFAULT ''"`
	Title              string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Mobile             string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
}

func (userOrgLocalFieldsV446) TableName() string { return "odm_user_org" }

// AddODMUserOrgLocalFields adds the local override flags and business fields.
func AddODMUserOrgLocalFields(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(userOrgLocalFieldsV446),
	); err != nil {
		return fmt.Errorf("同步账户本地组织字段失败: %w", err)
	}
	return nil
}
