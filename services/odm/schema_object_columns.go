// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

// SyncPublishedSchemaObjectColumns backfills the field directory from immutable
// published versions. It also keeps definitions used by historical records.
func SyncPublishedSchemaObjectColumns(ctx context.Context) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		engine := db.GetEngine(ctx)
		var existing []odm_model.BusinessObjectColumn
		if err := engine.Where("schema_definition_id > 0").Cols("column_key").Find(&existing); err != nil {
			return err
		}
		known := make(map[string]bool, len(existing))
		for _, column := range existing {
			known[column.ColumnKey] = true
		}
		var definitions []odm_model.SchemaDefinition
		if err := engine.Where("status = ?", odm_model.SchemaStatusPublished).Asc("id").Find(&definitions); err != nil {
			return err
		}
		for i := range definitions {
			if err := insertSchemaObjectColumns(ctx, &definitions[i], known); err != nil {
				return err
			}
		}
		return nil
	})
}

func insertPublishedSchemaDefinition(ctx context.Context, definition *odm_model.SchemaDefinition) error {
	if err := odm_model.InsertSchemaDefinition(ctx, definition); err != nil {
		return err
	}
	return insertSchemaObjectColumns(ctx, definition, nil)
}

func insertSchemaObjectColumns(ctx context.Context, definition *odm_model.SchemaDefinition, known map[string]bool) error {
	objectCode := schemaObjectBusinessCodes[definition.ObjectType]
	if objectCode == "" {
		return fmt.Errorf("未知 Schema 对象 %q", definition.ObjectType)
	}
	doc, err := ParseSchemaDocument([]byte(definition.SchemaJSON))
	if err != nil {
		return fmt.Errorf("读取 %s 分类 %d 的 Schema v%d 字段失败: %w", objectCode, definition.CategoryID, definition.Version, err)
	}
	for i, field := range doc.Fields {
		key := fmt.Sprintf("schema:%d:%s", definition.ID, field.Key)
		if known[key] {
			continue
		}
		column := &odm_model.BusinessObjectColumn{
			BusinessObjectCode: objectCode, ColumnKey: key, Label: field.Label,
			FieldType: schemaObjectColumnType(field.Control), Options: jsonColumnOptions(field.Options...),
			Nullable: !field.Required, Filterable: true,
			Sortable: field.Control != SchemaControlMultiSelect, SortOrder: i + 1, Enabled: true,
			SchemaDefinitionID: definition.ID, SchemaCategoryID: definition.CategoryID,
			SchemaVersion: definition.Version, SchemaFieldKey: field.Key, SchemaUnit: field.Unit,
		}
		if _, err := db.GetEngine(ctx).Insert(column); err != nil {
			return fmt.Errorf("同步 Schema 字段 %s 失败: %w", key, err)
		}
	}
	return nil
}

func schemaObjectColumnType(control string) string {
	switch control {
	case SchemaControlTextarea:
		return odm_model.ColumnFieldTextarea
	case SchemaControlNumber:
		return odm_model.ColumnFieldNumber
	case SchemaControlDate:
		return odm_model.ColumnFieldDate
	case SchemaControlDatetime:
		return odm_model.ColumnFieldDatetime
	case SchemaControlBoolean:
		return odm_model.ColumnFieldBool
	case SchemaControlSelect:
		return odm_model.ColumnFieldEnum
	case SchemaControlMultiSelect:
		return odm_model.ColumnFieldMultiEnum
	default:
		return odm_model.ColumnFieldText
	}
}
