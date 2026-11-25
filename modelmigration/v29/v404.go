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

// businessObjectParentV404 adds the parent object reference to the registry.
// 403 is already published, so the column is added by its own migration.
type businessObjectParentV404 struct {
	ID int64 `xorm:"pk autoincr"`

	ObjectType       string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'main' INDEX"`
	ParentObjectCode string `xorm:"VARCHAR(100) NOT NULL DEFAULT '' INDEX"`

	UpdatedAt time.Time `xorm:"updated"`
}

func (businessObjectParentV404) TableName() string { return "odm_business_object" }

// AddODMBusinessObjectParent adds parent_object_code so every sub object
// declares its main object. Existing rows keep an empty value until the startup
// sync fills it from the source registry.
func AddODMBusinessObjectParent(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(businessObjectParentV404),
	); err != nil {
		return fmt.Errorf("同步业务对象父级字段失败: %w", err)
	}
	return nil
}
