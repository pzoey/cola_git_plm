// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type userOrgDepartmentOverrideV400 struct {
	ID                 int64 `xorm:"pk autoincr"`
	DepartmentOverride bool  `xorm:"NOT NULL DEFAULT false"`
}

func (userOrgDepartmentOverrideV400) TableName() string { return "odm_user_org" }

func AddUserOrganizationDepartmentOverride(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(userOrgDepartmentOverrideV400))
	return err
}
