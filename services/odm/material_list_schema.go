// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"

	"xorm.io/builder"
)

type materialSchemaColumn struct {
	meta     odm_model.BusinessObjectColumn
	versions map[int]*SchemaField
	options  []SchemaOption
}

// MaterialSchemaListColumns exposes one selectable column per category and
// field key. Cells use the row's own version and category. The preference
// key stays stable when another version of the same category is published.
func MaterialSchemaListColumns(ctx context.Context) ([]*ListColumn, error) {
	var rows []odm_model.BusinessObjectColumn
	if err := db.GetEngine(ctx).Where("business_object_code = ? AND schema_definition_id > 0 AND enabled = ?", "material", true).
		Asc("schema_category_id").Desc("schema_version").Asc("sort_order").Find(&rows); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	categories, err := odm_model.ListAllCategories(ctx)
	if err != nil {
		return nil, err
	}
	categoryNames := make(map[int64]string, len(categories))
	for _, category := range categories {
		categoryNames[category.ID] = category.Name
	}

	fields := make(map[string]*materialSchemaColumn)
	var order []string
	labels := make(map[string]int)
	for _, col := range listColumnRegistry["material"] {
		labels[col.Label]++
	}
	for _, row := range rows {
		key := fmt.Sprintf("schema:%d:%s", row.SchemaCategoryID, row.SchemaFieldKey)
		field := fields[key]
		if field == nil {
			field = &materialSchemaColumn{meta: row, versions: make(map[int]*SchemaField)}
			fields[key] = field
			order = append(order, key)
			labels[row.Label]++
		}
		var options []SchemaOption
		if err := json.Unmarshal([]byte(row.Options), &options); err != nil {
			return nil, fmt.Errorf("读取 Schema 字段 %s 的选项失败: %w", row.ColumnKey, err)
		}
		field.versions[row.SchemaVersion] = &SchemaField{
			Key: row.SchemaFieldKey, Label: row.Label, Control: SchemaControlForColumnType(row.FieldType),
			Unit: row.SchemaUnit, Options: options,
		}
		for _, option := range options {
			if !slices.ContainsFunc(field.options, func(o SchemaOption) bool { return o.Value == option.Value }) {
				field.options = append(field.options, option)
			}
		}
	}

	cols := make([]*ListColumn, 0, len(order))
	valuesByMaterial := make(map[*odm_model.Material]map[string]any)
	for _, key := range order {
		field := fields[key]
		meta := field.meta
		label := meta.Label
		if labels[label] > 1 && categoryNames[meta.SchemaCategoryID] != "" {
			label += "（" + categoryNames[meta.SchemaCategoryID] + "）"
		}
		col := &ListColumn{Key: key, Label: label}
		col.Text = func(row any) string {
			material := row.(*odm_model.Material)
			entry := field.versions[material.SchemaVersion]
			if material.CategoryID != meta.SchemaCategoryID || entry == nil {
				return ""
			}
			values, ok := valuesByMaterial[material]
			if !ok {
				values = decodeExtJSON(material.ExtJSON)
				valuesByMaterial[material] = values
			}
			return requirementExtDisplayValue(entry, values[entry.Key])
		}
		dialect := setting.Database.Type
		expr := materialSchemaValueSQL(dialect, meta, field.versions)
		if expr != "" {
			col.FilterType = meta.FieldType
			col.FilterOptions = func(context.Context) []SchemaOption { return field.options }
			if meta.FieldType == odm_model.ColumnFieldBool {
				col.FilterOptions = nil
			}
			col.Filter = func(f *ListFilter) builder.Cond {
				return materialSchemaFilter(dialect, expr, f)
			}
			if meta.Sortable {
				col.SortExpression = expr
			}
		}
		cols = append(cols, col)
	}
	return cols, nil
}

// materialSchemaValueSQL is built solely from published, validated metadata.
// Filtering in SQL keeps pagination and both Excel export modes consistent.
func materialSchemaValueSQL(dialect setting.DatabaseType, field odm_model.BusinessObjectColumn, versions map[int]*SchemaField) string {
	if !schemaKeyPattern.MatchString(field.SchemaFieldKey) || len(versions) == 0 {
		return ""
	}
	versionNumbers := make([]int, 0, len(versions))
	for version := range versions {
		versionNumbers = append(versionNumbers, version)
	}
	slices.Sort(versionNumbers)
	versionSQL := make([]string, 0, len(versionNumbers))
	for _, version := range versionNumbers {
		versionSQL = append(versionSQL, strconv.Itoa(version))
	}
	document := "CASE WHEN JSON_VALID(ext_json) THEN ext_json ELSE NULL END"
	extract := "JSON_EXTRACT(" + document + ", '$." + field.SchemaFieldKey + "')"
	value := extract
	switch {
	case dialect.IsSQLite3():
		if field.FieldType == odm_model.ColumnFieldDatetime {
			value = "CAST(strftime('%s', " + value + ") AS INTEGER)"
		}
	case dialect.IsMySQL():
		value = "CASE WHEN JSON_TYPE(" + extract + ") <> 'NULL' THEN JSON_UNQUOTE(" + extract + ") END"
		switch field.FieldType {
		case odm_model.ColumnFieldBool:
			value = "(" + value + " = 'true')"
		case odm_model.ColumnFieldNumber:
			value = "(" + value + " + 0e0)"
		case odm_model.ColumnFieldDatetime:
			// RFC3339 values carry their own offset. TIMESTAMPDIFF keeps this
			// independent of the database connection's time zone.
			offset := "(CAST(SUBSTRING(" + value + ",21,2) AS SIGNED) * 3600 + CAST(SUBSTRING(" + value + ",24,2) AS SIGNED) * 60)"
			value = "(TIMESTAMPDIFF(SECOND, '1970-01-01', REPLACE(LEFT(" + value + ",19), 'T', ' ')) - CASE SUBSTRING(" + value + ",20,1) WHEN '+' THEN " + offset + " WHEN '-' THEN -" + offset + " ELSE 0 END)"
		}
	default:
		return ""
	}
	if field.FieldType == odm_model.ColumnFieldMultiEnum {
		value = "NULLIF(" + value + ", '[]')"
	}
	return fmt.Sprintf("(CASE WHEN category_id = %d AND schema_version IN (%s) THEN %s END)", field.SchemaCategoryID, strings.Join(versionSQL, ","), value)
}

func materialSchemaFilter(dialect setting.DatabaseType, expr string, filter *ListFilter) builder.Cond {
	switch filter.Type {
	case odm_model.ColumnFieldDate, odm_model.ColumnFieldDatetime:
		var rangeCond builder.Cond = builder.NewCond()
		if min, ok := parseListTime(filter.Min, filter.Type, filter.Loc); ok {
			rangeCond = rangeCond.And(builder.Expr(expr+" >= ?", materialSchemaTimeValue(min, filter.Type)))
		}
		if max, ok := parseListTime(filter.Max, filter.Type, filter.Loc); ok {
			if filter.Type == odm_model.ColumnFieldDate {
				rangeCond = rangeCond.And(builder.Expr(expr+" <= ?", materialSchemaTimeValue(max, filter.Type)))
			} else {
				if len(filter.Max) == len("2006-01-02") {
					max = max.AddDate(0, 0, 1)
				} else {
					max = max.Add(time.Minute)
				}
				rangeCond = rangeCond.And(builder.Expr(expr+" < ?", max.Unix()))
			}
		}
		return materialSchemaFilterWithEmpty(expr, filter, rangeCond)
	case odm_model.ColumnFieldMultiEnum:
		var anyValue builder.Cond = builder.NewCond()
		for _, value := range filter.Values {
			if dialect.IsMySQL() {
				anyValue = anyValue.Or(builder.Expr("JSON_CONTAINS("+expr+", JSON_QUOTE(?)) = 1", value))
			} else {
				anyValue = anyValue.Or(builder.Expr("EXISTS (SELECT 1 FROM json_each("+expr+") WHERE json_each.value = ?)", value))
			}
		}
		return materialSchemaFilterWithEmpty(expr, filter, anyValue)
	case odm_model.ColumnFieldBool:
		var anyValue builder.Cond = builder.NewCond()
		for _, value := range filter.Values {
			anyValue = anyValue.Or(builder.Expr(expr+" = ?", value == "true"))
		}
		return materialSchemaFilterWithEmpty(expr, filter, anyValue)
	default:
		return columnFilterCond(expr, filter)
	}
}

func materialSchemaFilterWithEmpty(expr string, filter *ListFilter, match builder.Cond) builder.Cond {
	if filter.Empty {
		return match.Or(builder.Expr(expr + " IS NULL"))
	}
	if filter.NotEmpty {
		return match.And(builder.Expr(expr + " IS NOT NULL"))
	}
	return match
}

func materialSchemaTimeValue(value time.Time, fieldType string) any {
	if fieldType == odm_model.ColumnFieldDate {
		return value.Format(time.DateOnly)
	}
	return value.Unix()
}
