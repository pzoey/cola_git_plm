// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"time"

	"gitea.dev/models/db"
)

// Field types of a business object column. They describe the stored value
// and drive the list column header filter and the Schema field catalog; they
// are not form controls.
const (
	ColumnFieldText      = "text"
	ColumnFieldTextarea  = "textarea"
	ColumnFieldEnum      = "enum"
	ColumnFieldMultiEnum = "multi_enum"
	ColumnFieldNumber    = "number"
	ColumnFieldBool      = "bool"
	ColumnFieldDate      = "date"
	ColumnFieldDatetime  = "datetime"
	ColumnFieldUser      = "user"
)

// IsValidColumnFieldType reports whether the field type is one of the nine
// declared types.
func IsValidColumnFieldType(fieldType string) bool {
	switch fieldType {
	case ColumnFieldText, ColumnFieldTextarea, ColumnFieldEnum, ColumnFieldMultiEnum, ColumnFieldNumber,
		ColumnFieldBool, ColumnFieldDate, ColumnFieldDatetime, ColumnFieldUser:
		return true
	}
	return false
}

// ColumnOptionSourcePrefix marks Options that name a registered option source
// (an existing label function or dictionary) instead of a literal JSON list.
const ColumnOptionSourcePrefix = "source:"

// BusinessObjectColumn is the persisted field definition of one business
// object column. Like odm_business_object it is written by the startup sync
// from the source registry or generated from a published category Schema.
// Common columns have no Schema definition ID.
type BusinessObjectColumn struct {
	ID int64 `xorm:"pk autoincr"`

	BusinessObjectCode string `xorm:"VARCHAR(100) NOT NULL INDEX UNIQUE(s)"`
	ColumnKey          string `xorm:"VARCHAR(100) NOT NULL UNIQUE(s)"`
	Label              string `xorm:"VARCHAR(255) NOT NULL"`
	FieldType          string `xorm:"VARCHAR(20) NOT NULL"`
	// Options is a JSON list of {"value","label"} or "source:<code>".
	Options string `xorm:"TEXT"`

	Nullable   bool `xorm:"NOT NULL DEFAULT false"`
	Filterable bool `xorm:"NOT NULL DEFAULT false"`
	Sortable   bool `xorm:"NOT NULL DEFAULT false"`
	// SchemaRef marks the common fields a Schema start condition may reference
	// (the field catalog). user columns are never referable.
	SchemaRef bool `xorm:"NOT NULL DEFAULT false"`
	SortOrder int  `xorm:"NOT NULL DEFAULT 0"`
	// Enabled is true while the source registers the column; the sync turns
	// it off for columns the source no longer declares instead of deleting.
	Enabled bool `xorm:"NOT NULL DEFAULT true INDEX"`

	SchemaDefinitionID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SchemaCategoryID   int64  `xorm:"NOT NULL DEFAULT 0"`
	SchemaVersion      int    `xorm:"NOT NULL DEFAULT 0"`
	SchemaFieldKey     string `xorm:"VARCHAR(64)"`
	SchemaUnit         string `xorm:"TEXT"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (BusinessObjectColumn) TableName() string {
	return "odm_business_object_column"
}

func init() {
	db.RegisterModel(new(BusinessObjectColumn))
}

// ListEnabledBusinessObjectColumns loads the common columns used by the registry cache.
func ListEnabledBusinessObjectColumns(ctx context.Context) ([]*BusinessObjectColumn, error) {
	items := make([]*BusinessObjectColumn, 0, 256)
	err := db.GetEngine(ctx).Where("enabled = ? AND schema_definition_id = 0", true).
		Asc("business_object_code").Asc("sort_order").Asc("id").Find(&items)
	return items, err
}
