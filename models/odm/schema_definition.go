// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

// Schema object types: the business object a category schema extends.
const (
	SchemaObjectRequirement    = "requirement"
	SchemaObjectTask           = "task"
	SchemaObjectMaterial       = "material"
	SchemaObjectProduct        = "product"
	SchemaObjectProductVersion = "product_version"
)

// Schema definition status. A draft may be edited or deleted; a published
// version is immutable and can only be enabled, disabled or made active.
const (
	SchemaStatusDraft     = "draft"
	SchemaStatusPublished = "published"
)

// Schema definition source.
const (
	SchemaSourceAdmin = "admin"
	SchemaSourceInit  = "init"
)

// IsValidSchemaObjectType reports whether the object type has categories.
func IsValidSchemaObjectType(objectType string) bool {
	switch objectType {
	case SchemaObjectRequirement, SchemaObjectTask, SchemaObjectMaterial, SchemaObjectProduct, SchemaObjectProductVersion:
		return true
	default:
		return false
	}
}

// SchemaDefinition stores one version of a category's extension-field schema
// (SDD §24.4, §26.1). The database is the runtime authority; repository JSON
// files are only the standard initialization baseline.
type SchemaDefinition struct {
	ID          int64     `xorm:"pk autoincr"`
	ObjectType  string    `xorm:"VARCHAR(30) NOT NULL UNIQUE(schema_category_version) INDEX(schema_category)"`
	CategoryID  int64     `xorm:"NOT NULL UNIQUE(schema_category_version) INDEX(schema_category)"`
	Version     int       `xorm:"NOT NULL UNIQUE(schema_category_version)"`
	Status      string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'draft' INDEX"`
	Enabled     bool      `xorm:"NOT NULL DEFAULT true"`
	SchemaJSON  string    `xorm:"TEXT NOT NULL"`
	ContentHash string    `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	Source      string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'admin'"`
	Note        string    `xorm:"VARCHAR(500)"`
	CreatedBy   int64     `xorm:"NOT NULL DEFAULT 0"`
	UpdatedBy   int64     `xorm:"NOT NULL DEFAULT 0"`
	PublishedBy int64     `xorm:"NOT NULL DEFAULT 0"`
	PublishedAt time.Time `xorm:"DATETIME"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (SchemaDefinition) TableName() string { return "odm_schema_definition" }

func init() { db.RegisterModel(new(SchemaDefinition)) }

// IsPublished reports whether the version is immutable.
func (s *SchemaDefinition) IsPublished() bool { return s.Status == SchemaStatusPublished }

// ListSchemaDefinitions returns all versions of a category, newest first.
func ListSchemaDefinitions(ctx context.Context, objectType string, categoryID int64) ([]*SchemaDefinition, error) {
	items := make([]*SchemaDefinition, 0)
	err := db.GetEngine(ctx).Where("object_type = ? AND category_id = ?", objectType, categoryID).
		Desc("version").Find(&items)
	return items, err
}

// CountSchemaDefinitionsByCategory returns category ID -> version count.
func CountSchemaDefinitionsByCategory(ctx context.Context, objectType string) (map[int64]int, error) {
	type row struct {
		CategoryID int64
		Total      int
	}
	rows := make([]row, 0)
	if err := db.GetEngine(ctx).Table("odm_schema_definition").Select("category_id, COUNT(*) AS total").
		Where("object_type = ?", objectType).GroupBy("category_id").Find(&rows); err != nil {
		return nil, err
	}
	result := make(map[int64]int, len(rows))
	for _, r := range rows {
		result[r.CategoryID] = r.Total
	}
	return result, nil
}

// GetSchemaDefinition returns nil, nil when the version does not exist.
func GetSchemaDefinition(ctx context.Context, objectType string, categoryID int64, version int) (*SchemaDefinition, error) {
	item := new(SchemaDefinition)
	has, err := db.GetEngine(ctx).Where("object_type = ? AND category_id = ? AND version = ?", objectType, categoryID, version).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// MaxSchemaVersion returns the highest version of a category, 0 when none.
func MaxSchemaVersion(ctx context.Context, objectType string, categoryID int64) (int, error) {
	item := new(SchemaDefinition)
	has, err := db.GetEngine(ctx).Where("object_type = ? AND category_id = ?", objectType, categoryID).
		Desc("version").Get(item)
	if err != nil || !has {
		return 0, err
	}
	return item.Version, nil
}

// HasSchemaDraft reports whether the category already has a draft version.
func HasSchemaDraft(ctx context.Context, objectType string, categoryID int64) (bool, error) {
	return db.GetEngine(ctx).Where("object_type = ? AND category_id = ? AND status = ?", objectType, categoryID, SchemaStatusDraft).
		Exist(new(SchemaDefinition))
}

// ListPublishedSchemaDefinitions returns the published versions, oldest first.
func ListPublishedSchemaDefinitions(ctx context.Context, objectType string, categoryID int64) ([]*SchemaDefinition, error) {
	items := make([]*SchemaDefinition, 0)
	err := db.GetEngine(ctx).Where("object_type = ? AND category_id = ? AND status = ?", objectType, categoryID, SchemaStatusPublished).
		Asc("version").Find(&items)
	return items, err
}

// InsertSchemaDefinition inserts a new version; the unique key rejects a
// duplicate (object type, category, version).
func InsertSchemaDefinition(ctx context.Context, item *SchemaDefinition) error {
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("保存 Schema 版本失败：%w", err)
	}
	return nil
}

// UpdateSchemaDraft overwrites the JSON of a draft. Published versions are
// never matched, so they cannot be overwritten.
func UpdateSchemaDraft(ctx context.Context, id int64, schemaJSON, contentHash, note string, updatedBy int64) error {
	affected, err := db.GetEngine(ctx).Where("id = ? AND status = ?", id, SchemaStatusDraft).
		Cols("schema_json", "content_hash", "note", "updated_by").
		Update(&SchemaDefinition{SchemaJSON: schemaJSON, ContentHash: contentHash, Note: note, UpdatedBy: updatedBy})
	if err != nil {
		return fmt.Errorf("保存 Schema 草稿失败：%w", err)
	}
	if affected != 1 {
		return fmt.Errorf("只有草稿可以修改，已发布版本不可覆盖")
	}
	return nil
}

// MarkSchemaPublished turns a draft into an immutable published version.
func MarkSchemaPublished(ctx context.Context, id, publishedBy int64, publishedAt time.Time) error {
	affected, err := db.GetEngine(ctx).Where("id = ? AND status = ?", id, SchemaStatusDraft).
		Cols("status", "enabled", "published_by", "published_at", "updated_by").
		Update(&SchemaDefinition{Status: SchemaStatusPublished, Enabled: true, PublishedBy: publishedBy, PublishedAt: publishedAt, UpdatedBy: publishedBy})
	if err != nil {
		return fmt.Errorf("发布 Schema 失败：%w", err)
	}
	if affected != 1 {
		return fmt.Errorf("只有草稿可以发布")
	}
	return nil
}

// SetSchemaEnabled enables or disables a published version.
func SetSchemaEnabled(ctx context.Context, id int64, enabled bool, updatedBy int64) error {
	affected, err := db.GetEngine(ctx).Where("id = ? AND status = ?", id, SchemaStatusPublished).
		Cols("enabled", "updated_by").Update(&SchemaDefinition{Enabled: enabled, UpdatedBy: updatedBy})
	if err != nil {
		return fmt.Errorf("更新 Schema 状态失败：%w", err)
	}
	if affected != 1 {
		return fmt.Errorf("只有已发布版本可以启用或停用")
	}
	return nil
}

// DeleteSchemaDraft deletes a draft. Published versions are never deleted.
func DeleteSchemaDraft(ctx context.Context, id int64) error {
	affected, err := db.GetEngine(ctx).Where("id = ? AND status = ?", id, SchemaStatusDraft).Delete(new(SchemaDefinition))
	if err != nil {
		return fmt.Errorf("删除 Schema 草稿失败：%w", err)
	}
	if affected != 1 {
		return fmt.Errorf("只有草稿可以删除，已发布版本不可删除")
	}
	return nil
}
