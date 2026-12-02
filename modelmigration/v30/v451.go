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

// businessObjectColumnV451 is the field definition of one business object
// column: label, field type, options and whether a list may filter or sort
// by it. Rows are written by the startup sync from the source registry.
type businessObjectColumnV451 struct {
	ID                 int64     `xorm:"pk autoincr"`
	BusinessObjectCode string    `xorm:"VARCHAR(100) NOT NULL INDEX UNIQUE(s)"`
	ColumnKey          string    `xorm:"VARCHAR(100) NOT NULL UNIQUE(s)"`
	Label              string    `xorm:"VARCHAR(255) NOT NULL"`
	FieldType          string    `xorm:"VARCHAR(20) NOT NULL"`
	Options            string    `xorm:"TEXT"`
	Nullable           bool      `xorm:"NOT NULL DEFAULT false"`
	Filterable         bool      `xorm:"NOT NULL DEFAULT false"`
	Sortable           bool      `xorm:"NOT NULL DEFAULT false"`
	SchemaRef          bool      `xorm:"NOT NULL DEFAULT false"`
	SortOrder          int       `xorm:"NOT NULL DEFAULT 0"`
	Enabled            bool      `xorm:"NOT NULL DEFAULT true INDEX"`
	CreatedAt          time.Time `xorm:"created"`
	UpdatedAt          time.Time `xorm:"updated"`
}

func (businessObjectColumnV451) TableName() string { return "odm_business_object_column" }

// AddODMBusinessObjectColumn creates the business object column table.
func AddODMBusinessObjectColumn(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(businessObjectColumnV451),
	); err != nil {
		return fmt.Errorf("同步业务对象字段表失败: %w", err)
	}
	return nil
}
