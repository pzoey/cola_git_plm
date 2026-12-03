// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// ErrSchemaNotActive is returned when a category has no active schema yet.
var ErrSchemaNotActive = errors.New("该分类尚未启用 Schema 版本")

// SchemaCategory is the common view of a requirement type or a task type.
type SchemaCategory struct {
	ObjectType    string
	ID            int64
	Code          string
	Name          string
	Enabled       bool
	ActiveVersion int
	VersionCount  int
}

// SchemaObjectLabel returns the Chinese name of a schema object type.
func SchemaObjectLabel(objectType string) string {
	switch objectType {
	case odm_model.SchemaObjectRequirement:
		return "工作事项分类"
	case odm_model.SchemaObjectTask:
		return "任务分类"
	case odm_model.SchemaObjectMaterial:
		return "物料分类"
	case odm_model.SchemaObjectProduct:
		return "产品主档分类"
	case odm_model.SchemaObjectProductVersion:
		return "产品版本分类"
	default:
		return objectType
	}
}

func requirementSchemaCategory(item *odm_model.RequirementType) *SchemaCategory {
	return &SchemaCategory{ObjectType: odm_model.SchemaObjectRequirement, ID: item.ID, Code: item.Code, Name: item.Name,
		Enabled: item.Status == "enabled", ActiveVersion: item.ActiveSchemaVersion}
}

func taskSchemaCategory(item *odm_model.TaskType) *SchemaCategory {
	return &SchemaCategory{ObjectType: odm_model.SchemaObjectTask, ID: item.ID, Code: item.Code, Name: item.Name,
		Enabled: item.Enabled, ActiveVersion: item.ActiveSchemaVersion}
}

// GetSchemaCategory loads a category of the object type by its stable ID.
func GetSchemaCategory(ctx context.Context, objectType string, categoryID int64) (*SchemaCategory, error) {
	switch objectType {
	case odm_model.SchemaObjectRequirement:
		item, err := odm_model.GetRequirementTypeByID(ctx, categoryID)
		if err != nil {
			return nil, err
		}
		return requirementSchemaCategory(item), nil
	case odm_model.SchemaObjectTask:
		item, err := odm_model.GetTaskTypeByID(ctx, categoryID)
		if err != nil {
			return nil, err
		}
		return taskSchemaCategory(item), nil
	case odm_model.SchemaObjectMaterial, odm_model.SchemaObjectProduct, odm_model.SchemaObjectProductVersion:
		item, err := odm_model.GetCategoryByID(ctx, categoryID)
		if err != nil {
			return nil, err
		}
		return catalogSchemaCategory(item, objectType), nil
	}
	return nil, fmt.Errorf("对象类型不正确")
}

// getSchemaCategoryByCode returns nil, nil when no category has the code.
func getSchemaCategoryByCode(ctx context.Context, objectType, code string) (*SchemaCategory, error) {
	switch objectType {
	case odm_model.SchemaObjectRequirement:
		item, err := odm_model.GetRequirementTypeByCode(ctx, code)
		if err != nil || item == nil {
			return nil, err
		}
		return requirementSchemaCategory(item), nil
	case odm_model.SchemaObjectTask:
		item, err := odm_model.GetTaskTypeByCode(ctx, code)
		if err != nil || item == nil {
			return nil, err
		}
		return taskSchemaCategory(item), nil
	case odm_model.SchemaObjectMaterial, odm_model.SchemaObjectProduct, odm_model.SchemaObjectProductVersion:
		item, err := odm_model.GetCategoryByCode(ctx, code)
		if err != nil || item == nil {
			return nil, err
		}
		return catalogSchemaCategory(item, objectType), nil
	}
	return nil, fmt.Errorf("对象类型不正确")
}

// ListSchemaCategories lists the categories of an object type with their
// active version and version count.
func ListSchemaCategories(ctx context.Context, objectType string) ([]*SchemaCategory, error) {
	result := make([]*SchemaCategory, 0)
	switch objectType {
	case odm_model.SchemaObjectRequirement:
		items, err := odm_model.ListRequirementTypes(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			result = append(result, requirementSchemaCategory(item))
		}
	case odm_model.SchemaObjectTask:
		items, err := odm_model.ListTaskTypes(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			result = append(result, taskSchemaCategory(item))
		}
	case odm_model.SchemaObjectMaterial, odm_model.SchemaObjectProduct, odm_model.SchemaObjectProductVersion:
		items, err := odm_model.ListAllCategories(ctx)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			result = append(result, catalogSchemaCategory(item, objectType))
		}
	default:
		return nil, fmt.Errorf("对象类型不正确")
	}
	counts, err := odm_model.CountSchemaDefinitionsByCategory(ctx, objectType)
	if err != nil {
		return nil, err
	}
	for _, item := range result {
		item.VersionCount = counts[item.ID]
	}
	return result, nil
}

func setCategoryActiveVersion(ctx context.Context, objectType string, categoryID int64, version int) error {
	var table string
	var column string
	switch objectType {
	case odm_model.SchemaObjectRequirement:
		table = "odm_work_item_type"
		column = "active_schema_version"
	case odm_model.SchemaObjectTask:
		table = "odm_task_type"
		column = "active_schema_version"
	case odm_model.SchemaObjectMaterial:
		table = "odm_category"
		column = "material_active_schema_version"
	case odm_model.SchemaObjectProduct:
		table = "odm_category"
		column = "product_active_schema_version"
	case odm_model.SchemaObjectProductVersion:
		table = "odm_category"
		column = "product_version_active_schema_version"
	default:
		return fmt.Errorf("对象类型不正确")
	}
	if _, err := db.GetEngine(ctx).Exec("UPDATE "+table+" SET "+column+" = ? WHERE id = ?", version, categoryID); err != nil {
		return fmt.Errorf("切换启用版本失败：%w", err)
	}
	return nil
}

func catalogSchemaCategory(item *odm_model.Category, objectType string) *SchemaCategory {
	active := 0
	switch objectType {
	case odm_model.SchemaObjectMaterial:
		active = item.MaterialActiveSchemaVersion
	case odm_model.SchemaObjectProduct:
		active = item.ProductActiveSchemaVersion
	case odm_model.SchemaObjectProductVersion:
		active = item.ProductVersionActiveSchemaVersion
	}
	return &SchemaCategory{
		ObjectType:    objectType,
		ID:            item.ID,
		Code:          item.Code,
		Name:          item.Name,
		Enabled:       item.Status == "enabled",
		ActiveVersion: active,
	}
}

// ValidateSchemaJSON parses a schema for the object type, including the
// common-field key conflict check, and returns its canonical JSON and hash.
func ValidateSchemaJSON(objectType, raw string) (*SchemaDocument, string, string, error) {
	if !odm_model.IsValidSchemaObjectType(objectType) {
		return nil, "", "", fmt.Errorf("对象类型不正确")
	}
	doc, err := ParseSchemaDocument([]byte(raw))
	if err != nil {
		return nil, "", "", err
	}
	if err := CheckSchemaKeyConflicts(objectType, doc); err != nil {
		return nil, "", "", err
	}
	canonical, hash, err := CanonicalSchemaJSON([]byte(raw))
	if err != nil {
		return nil, "", "", err
	}
	return doc, canonical, hash, nil
}

// LoadSchemaDocument reads a published version, including disabled ones, so
// historical records are rendered and validated with the version they were
// saved with. A missing version is an error: data is never written against an
// unknown schema.
func LoadSchemaDocument(ctx context.Context, objectType string, categoryID int64, version int) (*SchemaDocument, *odm_model.SchemaDefinition, error) {
	if version <= 0 {
		return nil, nil, fmt.Errorf("Schema 版本无效")
	}
	item, err := odm_model.GetSchemaDefinition(ctx, objectType, categoryID, version)
	if err != nil {
		return nil, nil, err
	}
	if item == nil || !item.IsPublished() {
		return nil, nil, fmt.Errorf("%s %d 的 Schema 版本 %d 不存在或尚未发布", SchemaObjectLabel(objectType), categoryID, version)
	}
	doc, err := ParseSchemaDocument([]byte(item.SchemaJSON))
	if err != nil {
		return nil, nil, fmt.Errorf("已发布 Schema 无法解析：%w", err)
	}
	return doc, item, nil
}

// LoadActiveSchema returns the version new records of the category use.
func LoadActiveSchema(ctx context.Context, objectType string, categoryID int64) (*SchemaDocument, int, error) {
	category, err := GetSchemaCategory(ctx, objectType, categoryID)
	if err != nil {
		return nil, 0, err
	}
	if category.ActiveVersion <= 0 {
		return nil, 0, ErrSchemaNotActive
	}
	doc, _, err := LoadSchemaDocument(ctx, objectType, categoryID, category.ActiveVersion)
	if err != nil {
		return nil, 0, err
	}
	return doc, category.ActiveVersion, nil
}

// ValidateRecordExtJSON validates a record's ext_json against the schema
// version stored on the record and returns the normalized JSON to save.
func ValidateRecordExtJSON(ctx context.Context, objectType string, categoryID int64, version int, extJSON string) (string, error) {
	doc, _, err := LoadSchemaDocument(ctx, objectType, categoryID, version)
	if err != nil {
		return "", err
	}
	normalized, _, err := doc.ValidateJSON(extJSON)
	return normalized, err
}

// ensureSchemaActor only requires a signed-in user. Who may maintain the
// Schema and action templates is decided by the menu and button permissions
// on the /odm configuration routes, not by the site administrator flag.
func ensureSchemaActor(doer *user_model.User) error {
	if doer == nil || doer.ID <= 0 {
		return fmt.Errorf("请先登录")
	}
	return nil
}

func checkSchemaNote(note string) (string, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 500 {
		return "", fmt.Errorf("版本说明不能超过 500 字")
	}
	return note, nil
}

// CreateSchemaDraft creates the next version of a category as a draft, copied
// from fromVersion (0: the latest version, or the empty baseline when the
// category has none). A category has at most one draft at a time.
func CreateSchemaDraft(ctx context.Context, doer *user_model.User, objectType string, categoryID int64, fromVersion int) (*odm_model.SchemaDefinition, error) {
	if err := ensureSchemaActor(doer); err != nil {
		return nil, err
	}
	var created *odm_model.SchemaDefinition
	err := db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := GetSchemaCategory(ctx, objectType, categoryID); err != nil {
			return err
		}
		hasDraft, err := odm_model.HasSchemaDraft(ctx, objectType, categoryID)
		if err != nil {
			return err
		}
		if hasDraft {
			return fmt.Errorf("该分类已有草稿，请先编辑、发布或删除现有草稿")
		}
		maxVersion, err := odm_model.MaxSchemaVersion(ctx, objectType, categoryID)
		if err != nil {
			return err
		}
		source := EmptySchemaJSON
		if fromVersion == 0 {
			fromVersion = maxVersion
		}
		if fromVersion > 0 {
			base, err := odm_model.GetSchemaDefinition(ctx, objectType, categoryID, fromVersion)
			if err != nil {
				return err
			}
			if base == nil {
				return fmt.Errorf("来源版本 %d 不存在", fromVersion)
			}
			source = base.SchemaJSON
		}
		canonical, hash, err := CanonicalSchemaJSON([]byte(source))
		if err != nil {
			return err
		}
		created = &odm_model.SchemaDefinition{
			ObjectType: objectType, CategoryID: categoryID, Version: maxVersion + 1,
			Status: odm_model.SchemaStatusDraft, Enabled: true, SchemaJSON: canonical, ContentHash: hash,
			Source: odm_model.SchemaSourceAdmin, CreatedBy: doer.ID, UpdatedBy: doer.ID,
		}
		return odm_model.InsertSchemaDefinition(ctx, created)
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func getSchemaVersionForUpdate(ctx context.Context, objectType string, categoryID int64, version int) (*odm_model.SchemaDefinition, error) {
	item, err := odm_model.GetSchemaDefinition(ctx, objectType, categoryID, version)
	if err != nil {
		return nil, err
	}
	if item == nil {
		return nil, fmt.Errorf("Schema 版本 %d 不存在", version)
	}
	return item, nil
}

// SaveSchemaDraft validates and saves the JSON of a draft. Published versions
// are rejected by the model, so they can never be overwritten.
func SaveSchemaDraft(ctx context.Context, doer *user_model.User, objectType string, categoryID int64, version int, raw, note string) error {
	if err := ensureSchemaActor(doer); err != nil {
		return err
	}
	note, err := checkSchemaNote(note)
	if err != nil {
		return err
	}
	resolved, err := resolveSchemaDictionaryOptions(ctx, raw)
	if err != nil {
		return err
	}
	_, canonical, hash, err := ValidateSchemaJSON(objectType, resolved)
	if err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		item, err := getSchemaVersionForUpdate(ctx, objectType, categoryID, version)
		if err != nil {
			return err
		}
		return odm_model.UpdateSchemaDraft(ctx, item.ID, canonical, hash, note, doer.ID)
	})
}

// CheckSchemaPublishable runs every publish check without writing anything:
// document rules, key conflicts and type stability against the published
// versions. It returns the compatibility warnings.
func CheckSchemaPublishable(ctx context.Context, objectType string, categoryID int64, raw string) ([]string, error) {
	resolved, err := resolveSchemaDictionaryOptions(ctx, raw)
	if err != nil {
		return nil, err
	}
	doc, _, _, err := ValidateSchemaJSON(objectType, resolved)
	if err != nil {
		return nil, err
	}
	return checkSchemaPublishable(ctx, objectType, categoryID, doc)
}

func checkSchemaPublishable(ctx context.Context, objectType string, categoryID int64, doc *SchemaDocument) ([]string, error) {
	publishedItems, err := odm_model.ListPublishedSchemaDefinitions(ctx, objectType, categoryID)
	if err != nil {
		return nil, err
	}
	published := make([]*SchemaDocument, 0, len(publishedItems))
	for _, item := range publishedItems {
		parsed, err := ParseSchemaDocument([]byte(item.SchemaJSON))
		if err != nil {
			return nil, fmt.Errorf("已发布版本 %d 无法解析：%w", item.Version, err)
		}
		published = append(published, parsed)
	}
	blocking, warnings := CompareSchemaDocuments(published, doc)
	if len(blocking) > 0 {
		return warnings, SchemaErrors(blocking)
	}
	return warnings, nil
}

// PublishSchemaVersion publishes a draft. The version becomes immutable. When
// activate is set, or the category has no active version, it also becomes
// the active version in the same transaction.
func PublishSchemaVersion(ctx context.Context, doer *user_model.User, objectType string, categoryID int64, version int, activate bool) ([]string, error) {
	if err := ensureSchemaActor(doer); err != nil {
		return nil, err
	}
	var warnings []string
	err := db.WithTx(ctx, func(ctx context.Context) error {
		category, err := GetSchemaCategory(ctx, objectType, categoryID)
		if err != nil {
			return err
		}
		item, err := getSchemaVersionForUpdate(ctx, objectType, categoryID, version)
		if err != nil {
			return err
		}
		if item.IsPublished() {
			return fmt.Errorf("版本 %d 已发布，不能重复发布", version)
		}
		resolved, err := resolveSchemaDictionaryOptions(ctx, item.SchemaJSON)
		if err != nil {
			return err
		}
		doc, canonical, hash, err := ValidateSchemaJSON(objectType, resolved)
		if err != nil {
			return err
		}
		warnings, err = checkSchemaPublishable(ctx, objectType, categoryID, doc)
		if err != nil {
			return err
		}
		if hash != item.ContentHash {
			if err := odm_model.UpdateSchemaDraft(ctx, item.ID, canonical, hash, item.Note, doer.ID); err != nil {
				return err
			}
			item.SchemaJSON, item.ContentHash = canonical, hash
		}
		if err := odm_model.MarkSchemaPublished(ctx, item.ID, doer.ID, time.Now()); err != nil {
			return err
		}
		if err := insertSchemaObjectColumns(ctx, item, nil); err != nil {
			return err
		}
		if activate || category.ActiveVersion == 0 {
			return setCategoryActiveVersion(ctx, objectType, categoryID, version)
		}
		return nil
	})
	return warnings, err
}

// ActivateSchemaVersion switches the version used by new records. Only an
// enabled published version can be activated; the switch is transactional.
func ActivateSchemaVersion(ctx context.Context, doer *user_model.User, objectType string, categoryID int64, version int) error {
	if err := ensureSchemaActor(doer); err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := GetSchemaCategory(ctx, objectType, categoryID); err != nil {
			return err
		}
		item, err := getSchemaVersionForUpdate(ctx, objectType, categoryID, version)
		if err != nil {
			return err
		}
		if !item.IsPublished() || !item.Enabled {
			return fmt.Errorf("只有已发布且启用的版本可以设为当前版本")
		}
		return setCategoryActiveVersion(ctx, objectType, categoryID, version)
	})
}

// SetSchemaVersionEnabled enables or disables a published version. A disabled
// version stays readable for historical records but cannot be activated. The
// active version cannot be disabled; switch to another version first.
func SetSchemaVersionEnabled(ctx context.Context, doer *user_model.User, objectType string, categoryID int64, version int, enabled bool) error {
	if err := ensureSchemaActor(doer); err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		category, err := GetSchemaCategory(ctx, objectType, categoryID)
		if err != nil {
			return err
		}
		item, err := getSchemaVersionForUpdate(ctx, objectType, categoryID, version)
		if err != nil {
			return err
		}
		if !enabled && category.ActiveVersion == version {
			return fmt.Errorf("当前启用的版本不能停用，请先把其他版本设为当前版本")
		}
		return odm_model.SetSchemaEnabled(ctx, item.ID, enabled, doer.ID)
	})
}

// DeleteSchemaVersionDraft deletes a draft; published versions are kept.
func DeleteSchemaVersionDraft(ctx context.Context, doer *user_model.User, objectType string, categoryID int64, version int) error {
	if err := ensureSchemaActor(doer); err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		item, err := getSchemaVersionForUpdate(ctx, objectType, categoryID, version)
		if err != nil {
			return err
		}
		return odm_model.DeleteSchemaDraft(ctx, item.ID)
	})
}
