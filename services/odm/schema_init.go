// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/log"
)

//go:embed schema_init/*.json
var standardSchemaFiles embed.FS

// StandardSchemaFile is one repository initialization file.
type StandardSchemaFile struct {
	Name         string          `json:"-"`
	ObjectType   string          `json:"object_type"`
	CategoryCode string          `json:"category_code"`
	Version      int             `json:"version"`
	Note         string          `json:"note"`
	Schema       json.RawMessage `json:"schema"`
}

// LoadStandardSchemaFiles reads and validates every embedded file.
func LoadStandardSchemaFiles() ([]*StandardSchemaFile, error) {
	entries, err := standardSchemaFiles.ReadDir("schema_init")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && path.Ext(entry.Name()) == ".json" {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	files := make([]*StandardSchemaFile, 0, len(names))
	for _, name := range names {
		data, err := standardSchemaFiles.ReadFile("schema_init/" + name)
		if err != nil {
			return nil, err
		}
		file := &StandardSchemaFile{Name: name}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(file); err != nil {
			return nil, fmt.Errorf("初始化文件 %s 格式错误：%w", name, err)
		}
		if !odm_model.IsValidSchemaObjectType(file.ObjectType) || file.CategoryCode == "" || file.Version <= 0 {
			return nil, fmt.Errorf("初始化文件 %s 缺少对象类型、分类编码或版本号", name)
		}
		if _, _, _, err := ValidateSchemaJSON(file.ObjectType, string(file.Schema)); err != nil {
			return nil, fmt.Errorf("初始化文件 %s 的 Schema 无效：%w", name, err)
		}
		files = append(files, file)
	}
	return files, nil
}

// StandardSchemaResult summarizes one initialization run.
type StandardSchemaResult struct {
	Inserted []string
	Skipped  []string
}

// InitializeStandardSchemas adds missing standard versions from the
// repository files. It never updates or deletes an existing version and never
// creates a category, so customer configuration is not overwritten.
func InitializeStandardSchemas(ctx context.Context) error {
	result, err := ApplyStandardSchemas(ctx, 0)
	if err != nil {
		log.Error("初始化分类 Schema 失败：%v", err)
		return nil
	}
	for _, item := range result.Inserted {
		log.Info("已补齐分类 Schema 标准版本：%s", item)
	}
	return nil
}

// StandardSchemaAllCategories is the category_code of a catalog baseline
// file (material, product, product_version). Such a file is applied only by
// the admin action, to every category of the matching category type that has
// no version of the object type yet; startup never applies it, so a category
// keeps "common fields only" until an administrator asks for the baseline.
const StandardSchemaAllCategories = "*"

// ApplyStandardSchemas is the shared body of the startup hook and the admin
// action; operatorID is recorded as creator (0 for startup).
func ApplyStandardSchemas(ctx context.Context, operatorID int64) (*StandardSchemaResult, error) {
	files, err := LoadStandardSchemaFiles()
	if err != nil {
		return nil, err
	}
	result := &StandardSchemaResult{}
	for _, file := range files {
		label := fmt.Sprintf("%s/%s v%d", file.ObjectType, file.CategoryCode, file.Version)
		if file.CategoryCode == StandardSchemaAllCategories {
			if operatorID <= 0 {
				continue
			}
			inserted, err := applyCatalogBaselineFile(ctx, file, operatorID)
			if err != nil {
				return result, fmt.Errorf("%s：%w", label, err)
			}
			if inserted > 0 {
				result.Inserted = append(result.Inserted, fmt.Sprintf("%s（%d 个分类）", label, inserted))
			} else {
				result.Skipped = append(result.Skipped, label+"（没有尚未配置的分类）")
			}
			continue
		}
		err := db.WithTx(ctx, func(ctx context.Context) error {
			outcome, err := applyStandardSchemaFile(ctx, file, operatorID)
			if err != nil {
				return err
			}
			switch outcome {
			case standardSchemaInserted:
				result.Inserted = append(result.Inserted, label)
			case standardSchemaCategoryMissing:
				result.Skipped = append(result.Skipped, label+"（分类不存在）")
			default:
				result.Skipped = append(result.Skipped, label+"（版本已存在，不覆盖）")
			}
			return nil
		})
		if err != nil {
			return result, fmt.Errorf("%s：%w", label, err)
		}
	}
	return result, nil
}

// applyCatalogBaselineFile writes a "*" baseline file into every category of
// the matching type (material categories for material, product categories for
// product and product_version) that has no version of the object type at all.
// A category with any version, published or draft, is customer configuration
// and is left alone. Each category is written in its own transaction.
func applyCatalogBaselineFile(ctx context.Context, file *StandardSchemaFile, operatorID int64) (int, error) {
	categoryType := odm_model.CategoryTypeProduct
	switch file.ObjectType {
	case odm_model.SchemaObjectMaterial:
		categoryType = odm_model.CategoryTypeMaterial
	case odm_model.SchemaObjectProduct, odm_model.SchemaObjectProductVersion:
	default:
		return 0, fmt.Errorf("通配分类只适用于物料、产品和产品版本")
	}
	categories, err := odm_model.ListAllCategories(ctx)
	if err != nil {
		return 0, err
	}
	counts, err := odm_model.CountSchemaDefinitionsByCategory(ctx, file.ObjectType)
	if err != nil {
		return 0, err
	}
	inserted := 0
	for _, item := range categories {
		if item.CategoryType != categoryType || item.Status != "enabled" || counts[item.ID] > 0 {
			continue
		}
		category := catalogSchemaCategory(item, file.ObjectType)
		err := db.WithTx(ctx, func(ctx context.Context) error {
			outcome, err := insertStandardSchemaVersion(ctx, file, category, operatorID)
			if err == nil && outcome == standardSchemaInserted {
				inserted++
			}
			return err
		})
		if err != nil {
			return inserted, fmt.Errorf("分类 %s：%w", item.Code, err)
		}
	}
	return inserted, nil
}

// standardSchemaOutcome is what applyStandardSchemaFile did with one file.
type standardSchemaOutcome int

const (
	standardSchemaInserted standardSchemaOutcome = iota
	standardSchemaCategoryMissing
	standardSchemaExists
	standardSchemaExistsDifferent
)

// applyStandardSchemaFile inserts the version of one initialization file
// when its category exists and the version is missing. It never updates or
// deletes a version; it only makes the inserted version the category's
// current one when the category has none yet. The caller runs it in a
// transaction.
func applyStandardSchemaFile(ctx context.Context, file *StandardSchemaFile, operatorID int64) (standardSchemaOutcome, error) {
	category, err := getSchemaCategoryByCode(ctx, file.ObjectType, file.CategoryCode)
	if err != nil {
		return 0, err
	}
	if category == nil {
		return standardSchemaCategoryMissing, nil
	}
	return insertStandardSchemaVersion(ctx, file, category, operatorID)
}

// insertStandardSchemaVersion inserts the file's version into one category
// unless that version number exists; see applyStandardSchemaFile.
func insertStandardSchemaVersion(ctx context.Context, file *StandardSchemaFile, category *SchemaCategory, operatorID int64) (standardSchemaOutcome, error) {
	existing, err := odm_model.GetSchemaDefinition(ctx, file.ObjectType, category.ID, file.Version)
	if err != nil {
		return 0, err
	}
	if existing != nil {
		_, hash, err := CanonicalSchemaJSON(file.Schema)
		if err != nil {
			return 0, err
		}
		if existing.ContentHash != hash {
			return standardSchemaExistsDifferent, nil
		}
		return standardSchemaExists, nil
	}
	resolved, err := resolveSchemaDictionaryOptions(ctx, string(file.Schema))
	if err != nil {
		return 0, err
	}
	_, canonical, hash, err := ValidateSchemaJSON(file.ObjectType, resolved)
	if err != nil {
		return 0, err
	}
	if err := insertPublishedSchemaDefinition(ctx, &odm_model.SchemaDefinition{
		ObjectType: file.ObjectType, CategoryID: category.ID, Version: file.Version,
		Status: odm_model.SchemaStatusPublished, Enabled: true, SchemaJSON: canonical, ContentHash: hash,
		Source: odm_model.SchemaSourceInit, Note: file.Note, CreatedBy: operatorID, UpdatedBy: operatorID,
		PublishedBy: operatorID, PublishedAt: time.Now(),
	}); err != nil {
		return 0, err
	}
	if category.ActiveVersion == 0 {
		if err := setCategoryActiveVersion(ctx, file.ObjectType, category.ID, file.Version); err != nil {
			return 0, err
		}
	}
	return standardSchemaInserted, nil
}
