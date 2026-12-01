// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	odm_model "gitea.dev/models/odm"
)

// Field sources in the catalog (SDD §26.2).
const (
	FieldSourceCommon    = "common"
	FieldSourceExtension = "extension"
	// FieldSourceComputed is a read-only judgement derived from other
	// requirement fields. It may only be used in start conditions; it is
	// never stored in ext_json and never written by a form.
	FieldSourceComputed = "computed"
)

// The purchase check judgement (V2.18): it is in the requirement catalog only
// when the schema has both the boolean needs_purchase_check and the select
// purchase_status. Satisfied means the assessment chose "no", or chose "yes"
// and purchase_status is done; empty means not assessed yet.
const (
	ProcessComputedPurchaseCheck      = "purchase_check_satisfied"
	processPurchaseCheckNeedKey       = "needs_purchase_check"
	processPurchaseCheckStatusKey     = "purchase_status"
	processPurchaseCheckStatusDone    = "done"
	processComputedPurchaseCheckLabel = "采购核查已满足"
)

// purchaseCheckApplies reports whether the schema has the two fields the
// purchase check judgement is derived from, with the expected controls.
func purchaseCheckApplies(doc *SchemaDocument) bool {
	if doc == nil {
		return false
	}
	need, status := doc.Field(processPurchaseCheckNeedKey), doc.Field(processPurchaseCheckStatusKey)
	return need != nil && need.Control == SchemaControlBoolean && status != nil && status.Control == SchemaControlSelect
}

// Condition operators of the first version (SDD §26.3).
const (
	OperatorEq          = "eq"
	OperatorNeq         = "neq"
	OperatorGt          = "gt"
	OperatorGte         = "gte"
	OperatorLt          = "lt"
	OperatorLte         = "lte"
	OperatorContains    = "contains"
	OperatorNotContains = "not_contains"
	OperatorIsEmpty     = "is_empty"
	OperatorIsNotEmpty  = "is_not_empty"
)

// schemaOperatorWhitelist follows SDD §26.3. textarea is a text value, so it
// uses the text operators.
var schemaOperatorWhitelist = map[string][]string{
	SchemaControlText:        {OperatorEq, OperatorNeq, OperatorIsEmpty, OperatorIsNotEmpty},
	SchemaControlTextarea:    {OperatorEq, OperatorNeq, OperatorIsEmpty, OperatorIsNotEmpty},
	SchemaControlSelect:      {OperatorEq, OperatorNeq, OperatorIsEmpty, OperatorIsNotEmpty},
	SchemaControlNumber:      {OperatorEq, OperatorNeq, OperatorGt, OperatorGte, OperatorLt, OperatorLte, OperatorIsEmpty, OperatorIsNotEmpty},
	SchemaControlBoolean:     {OperatorEq, OperatorIsEmpty, OperatorIsNotEmpty},
	SchemaControlDate:        {OperatorEq, OperatorGt, OperatorGte, OperatorLt, OperatorLte, OperatorIsEmpty, OperatorIsNotEmpty},
	SchemaControlDatetime:    {OperatorEq, OperatorGt, OperatorGte, OperatorLt, OperatorLte, OperatorIsEmpty, OperatorIsNotEmpty},
	SchemaControlMultiSelect: {OperatorContains, OperatorNotContains, OperatorIsEmpty, OperatorIsNotEmpty},
}

// OperatorsForFieldType returns a copy of the operators allowed for a type.
func OperatorsForFieldType(fieldType string) []string {
	return append([]string(nil), schemaOperatorWhitelist[fieldType]...)
}

// FieldCatalogEntry is one referable field (SDD §26.2).
type FieldCatalogEntry struct {
	Key       string         `json:"key"`
	Label     string         `json:"label"`
	Type      string         `json:"type"`
	Source    string         `json:"source"`
	Options   []SchemaOption `json:"options,omitempty"`
	Nullable  bool           `json:"nullable"`
	Operators []string       `json:"operators"`
}

// FieldCatalog is the merged list of common and extension fields of one
// category schema version.
type FieldCatalog struct {
	ObjectType    string               `json:"object_type"`
	CategoryID    int64                `json:"category_id"`
	CategoryCode  string               `json:"category_code"`
	CategoryName  string               `json:"category_name"`
	SchemaVersion int                  `json:"schema_version"`
	Fields        []*FieldCatalogEntry `json:"fields"`
}

// Field returns the entry with the key, or nil.
func (c *FieldCatalog) Field(key string) *FieldCatalogEntry {
	if c == nil {
		return nil
	}
	for _, field := range c.Fields {
		if field.Key == key {
			return field
		}
	}
	return nil
}

// requirementCommonFields are the requirement columns a start condition may
// reference. Rich text, identifiers and user/customer references are left out:
// they have no type in the eight-control whitelist. T03 added priority and
// the expected completion date.
func requirementCommonFields() []*FieldCatalogEntry {
	statusOptions := []SchemaOption{
		{Value: odm_model.RequirementStatusOpen, Label: "待跟进"},
		{Value: odm_model.RequirementStatusActive, Label: "处理中"},
		{Value: odm_model.RequirementStatusClosed, Label: "已关闭"},
	}
	sourceOptions := make([]SchemaOption, 0)
	for _, source := range []string{
		odm_model.RequirementSourceManual, odm_model.RequirementSourceMail, odm_model.RequirementSourcePhone,
		odm_model.RequirementSourceVisit, odm_model.RequirementSourceExhibition, odm_model.RequirementSourceOther,
	} {
		sourceOptions = append(sourceOptions, SchemaOption{Value: source, Label: odm_model.RequirementSourceLabel(source)})
	}
	priorityOptions := make([]SchemaOption, 0, len(odm_model.RequirementPriorities))
	for _, priority := range odm_model.RequirementPriorities {
		priorityOptions = append(priorityOptions, SchemaOption{Value: priority, Label: odm_model.RequirementPriorityLabel(priority)})
	}
	return []*FieldCatalogEntry{
		{Key: "title", Label: "工作事项标题", Type: SchemaControlText},
		{Key: "status", Label: "工作事项状态", Type: SchemaControlSelect, Options: statusOptions},
		{Key: "source_type", Label: "工作事项来源", Type: SchemaControlSelect, Options: sourceOptions},
		{Key: "priority", Label: "优先级", Type: SchemaControlSelect, Options: priorityOptions},
		{Key: "expected_completion_at", Label: "期望完成日期", Type: SchemaControlDate, Nullable: true},
		{Key: "expected_result", Label: "预期结果", Type: SchemaControlTextarea, Nullable: true},
		{Key: "acceptance_criteria", Label: "验收标准", Type: SchemaControlTextarea, Nullable: true},
		{Key: "created_at", Label: "创建时间", Type: SchemaControlDatetime},
	}
}

// taskCommonFields are the task columns exposed in the task catalog.
func taskCommonFields() []*FieldCatalogEntry {
	statusOptions := make([]SchemaOption, 0)
	for _, status := range []string{
		odm_model.ProjectTaskStatusPlanned, odm_model.ProjectTaskStatusPending, odm_model.ProjectTaskStatusInProgress, odm_model.ProjectTaskStatusCompleted,
		odm_model.ProjectTaskStatusRejected, odm_model.ProjectTaskStatusCancelled,
	} {
		statusOptions = append(statusOptions, SchemaOption{Value: status, Label: projectTaskStatusLabel(status)})
	}
	return []*FieldCatalogEntry{
		{Key: "task_title", Label: "任务标题", Type: SchemaControlText},
		{Key: "task_status", Label: "任务状态", Type: SchemaControlSelect, Options: statusOptions},
		{Key: "work_goal", Label: "工作目标", Type: SchemaControlTextarea, Nullable: true},
		{Key: "acceptance_criteria", Label: "完成标准", Type: SchemaControlTextarea, Nullable: true},
		{Key: "result_text", Label: "执行结果", Type: SchemaControlTextarea, Nullable: true},
		{Key: "due_at", Label: "截止时间", Type: SchemaControlDatetime, Nullable: true},
	}
}

func materialCommonFields() []*FieldCatalogEntry {
	statusOptions := []SchemaOption{
		{Value: "enabled", Label: "启用"},
		{Value: "disabled", Label: "停用"},
	}
	return []*FieldCatalogEntry{
		{Key: "material_code", Label: "物料编码", Type: SchemaControlText},
		{Key: "material_name", Label: "物料名称", Type: SchemaControlText},
		{Key: "specification", Label: "规格", Type: SchemaControlText, Nullable: true},
		{Key: "model", Label: "型号", Type: SchemaControlText, Nullable: true},
		{Key: "unit", Label: "单位", Type: SchemaControlText},
		{Key: "brand", Label: "品牌", Type: SchemaControlText, Nullable: true},
		{Key: "manufacturer", Label: "制造商", Type: SchemaControlText, Nullable: true},
		{Key: "status", Label: "物料状态", Type: SchemaControlSelect, Options: statusOptions},
		{Key: "created_at", Label: "创建时间", Type: SchemaControlDatetime},
	}
}

func productCommonFields() []*FieldCatalogEntry {
	statusOptions := []SchemaOption{
		{Value: "development", Label: "开发中"},
		{Value: "published", Label: "已发布"},
		{Value: "discontinued", Label: "已停产"},
	}
	return []*FieldCatalogEntry{
		{Key: "product_code", Label: "产品编码", Type: SchemaControlText},
		{Key: "product_name", Label: "产品名称", Type: SchemaControlText},
		{Key: "description", Label: "产品说明", Type: SchemaControlTextarea, Nullable: true},
		{Key: "product_status", Label: "产品状态", Type: SchemaControlSelect, Options: statusOptions},
		{Key: "created_at", Label: "创建时间", Type: SchemaControlDatetime},
	}
}

func productVersionCommonFields() []*FieldCatalogEntry {
	return []*FieldCatalogEntry{
		{Key: "version_code", Label: "版本编码", Type: SchemaControlText},
		{Key: "version_name", Label: "版本名称", Type: SchemaControlText, Nullable: true},
		{Key: "description", Label: "版本说明", Type: SchemaControlTextarea, Nullable: true},
		{Key: "branch_name", Label: "配置分支", Type: SchemaControlText, Nullable: true},
		{Key: "created_at", Label: "创建时间", Type: SchemaControlDatetime},
	}
}

// schemaReservedKeys are common column names of the object. Extension keys
// must not reuse them, even when the column is not referable, so a field key
// always means one thing.
var schemaReservedKeys = map[string][]string{
	odm_model.SchemaObjectRequirement: {
		"id", "requirement_code", "customer_id", "project_id", "product_version_id", "title", "description",
		"description_format", "expected_result", "acceptance_criteria", "requirement_type", "requirement_type_id",
		"owner_id", "status", "internal_review_status", "customer_confirm_status", "source_type",
		"source_mail_message_id", "source_note", "is_approved", "created_by", "created_at", "updated_at",
		"ext_json", "schema_version", "priority", "expected_completion_at", "approval_status", "updated_by",
	},
	odm_model.SchemaObjectTask: {
		"id", "task_code", "task_title", "description", "work_goal", "acceptance_criteria", "result_text",
		"task_type", "task_type_id", "requirement_id", "project_id", "lead_id", "product_id", "product_version_id",
		"branch_name", "business_type", "business_id", "initiator_id", "assignee_id", "task_status",
		"workflow_instance_id", "started_at", "due_at", "completed_at", "is_approved", "created_at", "updated_at",
		"ext_json", "schema_version", "priority", "approval_status", "released_at", "released_by",
	},
	odm_model.SchemaObjectMaterial: {
		"id", "material_code", "material_name", "category_id", "specification", "model", "unit",
		"brand", "manufacturer", "supplier_id", "supplier_material_code", "purchase_price", "currency",
		"min_purchase_qty", "storage_condition", "shelf_life_days", "inquiry_status", "status",
		"remark", "created_by", "updated_by", "created_at", "updated_at", "ext_json", "schema_version",
	},
	odm_model.SchemaObjectProduct: {
		"id", "product_code", "product_name", "category_id", "description", "product_status", "status",
		"owner_id", "created_by", "updated_by", "created_at", "updated_at", "ext_json", "schema_version",
		"current_release_id",
	},
	odm_model.SchemaObjectProductVersion: {
		"id", "product_id", "version_code", "version_name", "category_id", "schema_category_id",
		"description", "branch_name", "version_status", "status", "source_version_id", "source_commit_sha",
		"created_by", "updated_by", "created_at", "updated_at", "ext_json", "schema_version",
	},
}

func commonFieldsFor(objectType string) []*FieldCatalogEntry {
	var fields []*FieldCatalogEntry
	switch objectType {
	case odm_model.SchemaObjectRequirement:
		fields = requirementCommonFields()
	case odm_model.SchemaObjectTask:
		fields = taskCommonFields()
	case odm_model.SchemaObjectMaterial:
		fields = materialCommonFields()
	case odm_model.SchemaObjectProduct:
		fields = productCommonFields()
	case odm_model.SchemaObjectProductVersion:
		fields = productVersionCommonFields()
	}
	for _, field := range fields {
		field.Source = FieldSourceCommon
		field.Operators = OperatorsForFieldType(field.Type)
	}
	return fields
}

// CheckSchemaKeyConflicts rejects extension keys that collide with the
// object's common fields (SDD §26.2: a conflict blocks publishing).
func CheckSchemaKeyConflicts(objectType string, doc *SchemaDocument) error {
	reserved := map[string]bool{}
	for _, key := range schemaReservedKeys[objectType] {
		reserved[key] = true
	}
	for _, field := range commonFieldsFor(objectType) {
		reserved[field.Key] = true
	}
	errs := SchemaErrors{}
	for _, field := range doc.Fields {
		if reserved[field.Key] {
			errs = append(errs, fmt.Sprintf("字段 key %q 与公共字段冲突，请换一个 key", field.Key))
		}
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// BuildFieldCatalog merges common fields and the document's extension fields.
// It is pure, so the admin preview can show the catalog of a draft.
func BuildFieldCatalog(objectType string, category *SchemaCategory, version int, doc *SchemaDocument) (*FieldCatalog, error) {
	if !odm_model.IsValidSchemaObjectType(objectType) {
		return nil, fmt.Errorf("对象类型不正确")
	}
	catalog := &FieldCatalog{ObjectType: objectType, SchemaVersion: version, Fields: commonFieldsFor(objectType)}
	if category != nil {
		catalog.CategoryID, catalog.CategoryCode, catalog.CategoryName = category.ID, category.Code, category.Name
	}
	if doc == nil {
		return catalog, nil
	}
	if err := CheckSchemaKeyConflicts(objectType, doc); err != nil {
		return nil, err
	}
	for _, field := range doc.Fields {
		catalog.Fields = append(catalog.Fields, &FieldCatalogEntry{
			Key: field.Key, Label: field.Label, Type: field.Control, Source: FieldSourceExtension,
			Options: append([]SchemaOption(nil), field.Options...), Nullable: !field.Required,
			Operators: OperatorsForFieldType(field.Control),
		})
	}
	if objectType == odm_model.SchemaObjectRequirement && purchaseCheckApplies(doc) && catalog.Field(ProcessComputedPurchaseCheck) == nil {
		catalog.Fields = append(catalog.Fields, &FieldCatalogEntry{
			Key: ProcessComputedPurchaseCheck, Label: processComputedPurchaseCheckLabel, Type: SchemaControlBoolean,
			Source: FieldSourceComputed, Nullable: true, Operators: OperatorsForFieldType(SchemaControlBoolean),
		})
	}
	return catalog, nil
}

// GetFieldCatalog returns the read-only field catalog of a published schema
// version (SDD §26.2). version 0 means the category's active version; a
// category without an active schema returns only the common fields.
func GetFieldCatalog(ctx context.Context, objectType string, categoryID int64, version int) (*FieldCatalog, error) {
	category, err := GetSchemaCategory(ctx, objectType, categoryID)
	if err != nil {
		return nil, err
	}
	if version == 0 {
		version = category.ActiveVersion
	}
	if version == 0 {
		return BuildFieldCatalog(objectType, category, 0, nil)
	}
	doc, _, err := LoadSchemaDocument(ctx, objectType, categoryID, version)
	if err != nil {
		return nil, err
	}
	return BuildFieldCatalog(objectType, category, version, doc)
}

// GetRequirementFieldCatalog is the catalog entry point for task templates:
// requirement common fields plus the extension fields of the requirement
// category schema version.
func GetRequirementFieldCatalog(ctx context.Context, requirementTypeID int64, schemaVersion int) (*FieldCatalog, error) {
	return GetFieldCatalog(ctx, odm_model.SchemaObjectRequirement, requirementTypeID, schemaVersion)
}

// FieldReference is a field reference to check, for example one condition of
// a task template (T07 stores and evaluates conditions; T02 only checks them).
// FieldType is the type snapshot saved with the reference. Value is the
// comparison value; it must be nil for is_empty and is_not_empty.
type FieldReference struct {
	ObjectType    string `json:"object_type"`
	CategoryID    int64  `json:"category_id"`
	SchemaVersion int    `json:"schema_version"`
	Key           string `json:"key"`
	Source        string `json:"source"`
	FieldType     string `json:"field_type"`
	Operator      string `json:"operator"`
	Value         any    `json:"value,omitempty"`
}

// ValidateFieldReference checks object, category, schema version, key, source,
// field type and operator against the catalog of that schema version, then the
// comparison value. It returns the referenced catalog entry.
func ValidateFieldReference(ctx context.Context, ref FieldReference) (*FieldCatalogEntry, error) {
	if !odm_model.IsValidSchemaObjectType(ref.ObjectType) {
		return nil, fmt.Errorf("字段引用的对象类型不正确")
	}
	if ref.CategoryID <= 0 {
		return nil, fmt.Errorf("字段引用缺少分类")
	}
	if ref.SchemaVersion <= 0 && ref.Source == FieldSourceExtension {
		return nil, fmt.Errorf("扩展字段引用必须指定 Schema 版本")
	}
	catalog, err := GetFieldCatalog(ctx, ref.ObjectType, ref.CategoryID, ref.SchemaVersion)
	if err != nil {
		return nil, err
	}
	return ValidateFieldReferenceInCatalog(catalog, ref)
}

// ValidateFieldReferenceInCatalog is the pure part of ValidateFieldReference.
func ValidateFieldReferenceInCatalog(catalog *FieldCatalog, ref FieldReference) (*FieldCatalogEntry, error) {
	if catalog == nil {
		return nil, fmt.Errorf("字段目录不存在")
	}
	if ref.ObjectType != catalog.ObjectType || ref.CategoryID != catalog.CategoryID {
		return nil, fmt.Errorf("字段引用的对象或分类与字段目录不一致")
	}
	if ref.Source == FieldSourceExtension && ref.SchemaVersion != catalog.SchemaVersion {
		return nil, fmt.Errorf("字段引用的 Schema 版本与字段目录不一致")
	}
	entry := catalog.Field(ref.Key)
	if entry == nil {
		return nil, fmt.Errorf("字段 %q 不在该分类的字段目录中", ref.Key)
	}
	if ref.Source != entry.Source {
		return nil, fmt.Errorf("字段 %q 的来源应为 %s", ref.Key, entry.Source)
	}
	if ref.FieldType != entry.Type {
		return nil, fmt.Errorf("字段 %q 的类型已变为 %s，与引用时的 %s 不一致", ref.Key, entry.Type, ref.FieldType)
	}
	allowed := false
	for _, op := range entry.Operators {
		if op == ref.Operator {
			allowed = true
			break
		}
	}
	if !allowed {
		return nil, fmt.Errorf("字段 %q（%s）不支持操作符 %q", ref.Key, SchemaControlLabel(entry.Type), ref.Operator)
	}
	if err := validateReferenceValue(entry, ref.Operator, ref.Value); err != nil {
		return nil, fmt.Errorf("字段 %q 的比较值无效：%w", ref.Key, err)
	}
	return entry, nil
}

func validateReferenceValue(entry *FieldCatalogEntry, operator string, value any) error {
	if operator == OperatorIsEmpty || operator == OperatorIsNotEmpty {
		if value != nil {
			return fmt.Errorf("判断是否为空时不需要比较值")
		}
		return nil
	}
	if isEmptySchemaValue(value) {
		return fmt.Errorf("缺少比较值")
	}
	hasOption := func(v string) bool {
		for _, option := range entry.Options {
			if option.Value == v {
				return true
			}
		}
		return false
	}
	switch entry.Type {
	case SchemaControlText, SchemaControlTextarea:
		text, ok := value.(string)
		if !ok || utf8.RuneCountInString(text) > schemaDefaultTextMax {
			return fmt.Errorf("须为不超过 %d 字的文本", schemaDefaultTextMax)
		}
	case SchemaControlSelect, SchemaControlMultiSelect:
		text, ok := value.(string)
		if !ok || !hasOption(text) {
			return fmt.Errorf("须为该字段的一个选项")
		}
	case SchemaControlNumber:
		if _, err := schemaNumber(value); err != nil {
			return err
		}
		if _, ok := value.(string); ok {
			return fmt.Errorf("须为数字")
		}
	case SchemaControlBoolean:
		if _, ok := value.(bool); !ok {
			return fmt.Errorf("须为 true 或 false")
		}
	case SchemaControlDate:
		text, ok := value.(string)
		if _, err := time.Parse("2006-01-02", text); !ok || err != nil {
			return fmt.Errorf("须为 YYYY-MM-DD 日期")
		}
	case SchemaControlDatetime:
		text, ok := value.(string)
		if _, err := time.Parse(time.RFC3339, text); !ok || err != nil {
			return fmt.Errorf("须为 RFC 3339 日期时间")
		}
	default:
		return fmt.Errorf("字段类型不受支持")
	}
	return nil
}

// CompareSchemaDocuments compares a new version with the published versions of
// the same category. A key whose control type changes is blocking: a key keeps
// one meaning across versions (SDD §26.2), a different type needs a new key.
// Removed fields, removed options and changed required flags are reported as
// warnings so the administrator sees what references may be affected.
func CompareSchemaDocuments(published []*SchemaDocument, next *SchemaDocument) (blocking, warnings []string) {
	seenType := map[string]string{}
	for _, doc := range published {
		for _, field := range doc.Fields {
			seenType[field.Key] = field.Control
		}
	}
	for _, field := range next.Fields {
		if previous, ok := seenType[field.Key]; ok && previous != field.Control {
			blocking = append(blocking, fmt.Sprintf("字段 %q 在已发布版本中是%s，不能改为%s；如需不同类型请使用新的 key",
				field.Key, SchemaControlLabel(previous), SchemaControlLabel(field.Control)))
		}
	}
	if len(published) == 0 {
		return blocking, warnings
	}
	latest := published[len(published)-1]
	for _, old := range latest.Fields {
		current := next.Field(old.Key)
		if current == nil {
			warnings = append(warnings, fmt.Sprintf("字段 %q（%s）在新版本中被移除", old.Key, old.Label))
			continue
		}
		if old.Required != current.Required {
			warnings = append(warnings, fmt.Sprintf("字段 %q 的必填设置发生变化", old.Key))
		}
		removed := make([]string, 0)
		for _, option := range old.Options {
			if !current.HasOption(option.Value) {
				removed = append(removed, option.Value)
			}
		}
		if len(removed) > 0 {
			warnings = append(warnings, fmt.Sprintf("字段 %q 移除了选项：%s", old.Key, strings.Join(removed, "、")))
		}
	}
	return blocking, warnings
}

// MarshalFieldCatalog returns the catalog as indented JSON for the admin page.
func MarshalFieldCatalog(catalog *FieldCatalog) string {
	data, err := json.MarshalIndent(catalog, "", "  ")
	if err != nil {
		return ""
	}
	return string(data)
}
