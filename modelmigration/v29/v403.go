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

// businessObjectV403 is the persistent registration of source-defined business
// objects. Rows are inserted and maintained by the startup sync, so the
// migration only creates the table.
type businessObjectV403 struct {
	ID int64 `xorm:"pk autoincr"`

	Code        string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Name        string `xorm:"VARCHAR(255) NOT NULL"`
	Description string `xorm:"VARCHAR(1000)"`

	ModelName   string `xorm:"VARCHAR(100) NOT NULL"`
	DBTableName string `xorm:"'table_name' VARCHAR(100) NOT NULL"`

	ObjectType string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'main' INDEX"`

	SupportsDataPermission bool   `xorm:"NOT NULL DEFAULT false"`
	ResolverKey            string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`

	Enabled    bool `xorm:"NOT NULL DEFAULT true"`
	Registered bool `xorm:"NOT NULL DEFAULT true INDEX"`

	SortOrder int `xorm:"NOT NULL DEFAULT 0 INDEX"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (businessObjectV403) TableName() string { return "odm_business_object" }

// AddODMBusinessObjectRegistry creates the business object registry table used
// by data permission configuration and object queries. No rows are seeded here:
// the startup sync owns them.
func AddODMBusinessObjectRegistry(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(businessObjectV403),
	); err != nil {
		return fmt.Errorf("同步业务对象注册表失败: %w", err)
	}
	return nil
}
