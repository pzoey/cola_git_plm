// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// T03: a requirement has common columns plus the extension fields of its
// category schema (PRD §24.2, SDD §24.2/§26). The category is chosen once at
// creation; the record keeps the schema version it was saved with, so later
// schema versions never change how an existing requirement is shown or edited.

// RequirementExtPrefix is the form-name prefix of the extension fields of one
// requirement category. The category ID is part of the name, so fields of a
// category that was not selected can never be read as the selected one's.
func RequirementExtPrefix(categoryID int64) string {
	return SchemaFormPrefix + strconv.FormatInt(categoryID, 10) + "."
}

// resolveNewRequirementCategory picks the category of a new requirement by ID
// (web form) or by name (mail conversion, API). Only enabled categories may be
// assigned to a new requirement.
func resolveNewRequirementCategory(ctx context.Context, input *RequirementInput) (*odm_model.RequirementType, error) {
	var item *odm_model.RequirementType
	if input.RequirementTypeID > 0 {
		found, err := odm_model.GetRequirementTypeByID(ctx, input.RequirementTypeID)
		if err != nil {
			return nil, fmt.Errorf("请选择有效的工作事项分类")
		}
		item = found
	} else {
		name := strings.TrimSpace(input.RequirementType)
		if name == "" {
			return nil, fmt.Errorf("请选择工作事项分类")
		}
		found, err := odm_model.GetRequirementTypeByName(ctx, name)
		if err != nil {
			return nil, err
		}
		if found == nil {
			return nil, fmt.Errorf("工作事项分类不存在，请选择后台启用的分类")
		}
		item = found
	}
	if item.Status != "enabled" {
		return nil, fmt.Errorf("工作事项分类「%s」已停用，请选择后台启用的分类", item.Name)
	}
	input.RequirementTypeID, input.RequirementType = item.ID, item.Name
	return item, nil
}

// requirementExtProvided reports whether the caller sent extension data at all.
func requirementExtProvided(input RequirementInput) bool {
	return input.ExtForm != nil || input.ExtValues != nil
}

// requirementExtValues collects the raw extension values of the category from
// the web form or the API map. Posted names of another category or outside the
// schema are rejected instead of silently dropped.
func requirementExtValues(doc *SchemaDocument, categoryID int64, input RequirementInput) (map[string]any, error) {
	if input.ExtForm == nil {
		values := make(map[string]any, len(input.ExtValues))
		for key, value := range input.ExtValues {
			values[key] = value
		}
		return values, nil
	}
	prefix := RequirementExtPrefix(categoryID)
	for name := range input.ExtForm {
		if strings.HasPrefix(name, SchemaFormPrefix) && !strings.HasPrefix(name, prefix) {
			return nil, fmt.Errorf("提交的内容与当前工作事项分类不符，请刷新页面后重试")
		}
	}
	if doc == nil {
		values := map[string]any{}
		for name, items := range input.ExtForm {
			if key, ok := strings.CutPrefix(name, prefix); ok && strings.TrimSpace(strings.Join(items, "")) != "" {
				values[key] = items
			}
		}
		return values, nil
	}
	if unknown := doc.UnknownFormKeys(input.ExtForm, prefix); len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("字段 %s 不属于当前工作事项分类，请刷新页面后重试", strings.Join(unknown, "、"))
	}
	return doc.ReadForm(input.ExtForm, prefix), nil
}

// buildRequirementExt validates the extension values against the schema
// version on the server and returns the JSON to store. A category without an
// active schema has no extension fields: the record stores version 0 and an
// empty ext_json, and any posted extension value is rejected.
func buildRequirementExt(ctx context.Context, fill *SchemaFillContext, doc *SchemaDocument, categoryID int64, input RequirementInput) (string, error) {
	values, err := requirementExtValues(doc, categoryID, input)
	if err != nil {
		return "", err
	}
	if doc == nil {
		if len(values) > 0 {
			return "", fieldConfigError(errors.New("requirement category schema version has no fields"))
		}
		return "", nil
	}
	if fill != nil {
		if err := ApplySchemaDefaults(ctx, fill, doc, values); err != nil {
			return "", err
		}
	}
	normalized, err := doc.ValidateData(values)
	if err != nil {
		return "", err
	}
	return encodeExtJSON(normalized)
}

// requirementTemplateInitiation returns the parsed template config when the
// template a requirement write uses fixes the registration fields (V2.18),
// or nil when there is no template or it has no initiation: the caller then
// keeps the full-schema behavior. With initiation the template must have
// been checked against the schema version the write uses.
func requirementTemplateInitiation(tpl *odm_model.RequirementProcessTemplate, schemaVersion int) (*ProcessTemplateConfig, error) {
	if tpl == nil {
		return nil, nil
	}
	cfg, err := ParseProcessTemplateConfig(tpl.ConfigJSON)
	if err != nil {
		return nil, fmt.Errorf("配置错误：行动项模板 v%d 无法解析：%w", tpl.Version, err)
	}
	if !cfg.HasInitiation() {
		return nil, nil
	}
	if tpl.RequirementSchemaVersion != schemaVersion {
		return nil, fieldConfigError(fmt.Errorf("行动项模板 v%d 的发起字段按需求 Schema v%d 配置，与本次使用的 Schema v%d 不一致", tpl.Version, tpl.RequirementSchemaVersion, schemaVersion))
	}
	return cfg, nil
}

// storedRequirementInitiation returns the initiation of the template the
// requirement's first-round process instance was generated from, checked
// against the schema version stored on the record. A requirement without an
// instance has no initiation; an instance whose template cannot be read is a
// configuration error.
func storedRequirementInitiation(ctx context.Context, item *odm_model.ProjectRequirement) (*ProcessTemplateConfig, error) {
	tpl, err := storedRequirementTemplate(ctx, item)
	if err != nil {
		return nil, err
	}
	return requirementTemplateInitiation(tpl, item.SchemaVersion)
}

// storedRequirementTemplate returns the template of the requirement's
// first-round process instance (including a template no longer enabled), or
// nil when the requirement has no instance.
func storedRequirementTemplate(ctx context.Context, item *odm_model.ProjectRequirement) (*odm_model.RequirementProcessTemplate, error) {
	if item == nil || item.ID <= 0 {
		return nil, nil
	}
	instance, err := odm_model.GetRequirementProcessInstance(ctx, item.ID, processFirstRound)
	if err != nil {
		return nil, err
	}
	if instance == nil {
		return nil, nil
	}
	tpl, err := inheritedProcessTemplate(ctx, item, instance)
	if err != nil {
		return nil, fmt.Errorf("配置错误：本需求保存的行动项模板 v%d 无法读取，请联系管理员（%s）", instance.TemplateVersion, err.Error())
	}
	return tpl, nil
}

// initiationDocument returns a schema document with only the registration
// fields, in initiation order, whose Required comes from initiation instead
// of the schema. Forms, defaults and the registration check all use it, so
// what the form marks required is exactly what the save requires.
func initiationDocument(doc *SchemaDocument, cfg *ProcessTemplateConfig) (*SchemaDocument, error) {
	result := &SchemaDocument{byKey: map[string]*SchemaField{}}
	if doc == nil || !cfg.HasInitiation() {
		return result, nil
	}
	result.Title, result.Description = doc.Title, doc.Description
	for _, entry := range cfg.Initiation.Fields {
		if entry == nil {
			continue
		}
		field := doc.Field(entry.Key)
		if field == nil {
			return nil, fieldConfigError(fmt.Errorf("发起字段 %q 不在工作事项分类 Schema 中", entry.Key))
		}
		copied := *field
		copied.Required = entry.Required
		result.Fields = append(result.Fields, &copied)
		result.byKey[copied.Key] = &copied
	}
	return result, nil
}

// requirementInitiationValues collects the registration values of the
// category. Besides the checks of requirementExtValues, any extension field
// outside initiation is rejected, including result fields that are in the
// schema: action items write those back, registration never does.
func requirementInitiationValues(doc, initDoc *SchemaDocument, categoryID int64, input RequirementInput) (map[string]any, error) {
	rejected := map[string]bool{}
	if input.ExtForm == nil {
		for key := range input.ExtValues {
			if initDoc.Field(key) == nil {
				rejected[key] = true
			}
		}
	} else {
		prefix := RequirementExtPrefix(categoryID)
		for name := range input.ExtForm {
			if strings.HasPrefix(name, SchemaFormPrefix) && !strings.HasPrefix(name, prefix) {
				return nil, fmt.Errorf("提交的内容与当前工作事项分类不符，请刷新页面后重试")
			}
			if key, ok := strings.CutPrefix(name, prefix); ok && initDoc.Field(key) == nil {
				rejected[key] = true
			}
		}
	}
	if len(rejected) > 0 {
		results, unknown := make([]string, 0), make([]string, 0)
		for key := range rejected {
			if doc != nil && doc.Field(key) != nil {
				results = append(results, key)
			} else {
				unknown = append(unknown, key)
			}
		}
		sort.Strings(results)
		sort.Strings(unknown)
		if len(unknown) > 0 {
			return nil, fmt.Errorf("字段 %s 不属于当前工作事项分类，请刷新页面后重试", strings.Join(unknown, "、"))
		}
		return nil, fmt.Errorf("字段 %s 由行动项完成时回填，登记时不能填写", strings.Join(results, "、"))
	}
	if input.ExtForm == nil {
		values := make(map[string]any, len(input.ExtValues))
		for key, value := range input.ExtValues {
			values[key] = value
		}
		return values, nil
	}
	return initDoc.ReadForm(input.ExtForm, RequirementExtPrefix(categoryID)), nil
}

// buildRequirementInitiationExt is buildRequirementExt for a template with
// initiation: only registration fields are accepted, defaults apply only to
// them, and required comes from initiation. Result fields stay absent.
func buildRequirementInitiationExt(ctx context.Context, fill *SchemaFillContext, doc *SchemaDocument, cfg *ProcessTemplateConfig, categoryID int64, input RequirementInput) (string, error) {
	if doc == nil {
		return buildRequirementExt(ctx, fill, nil, categoryID, input)
	}
	initDoc, err := initiationDocument(doc, cfg)
	if err != nil {
		return "", err
	}
	values, err := requirementInitiationValues(doc, initDoc, categoryID, input)
	if err != nil {
		return "", err
	}
	if fill != nil {
		if err := ApplySchemaDefaults(ctx, fill, initDoc, values); err != nil {
			return "", err
		}
	}
	normalized, err := initDoc.ValidateData(values)
	if err != nil {
		return "", err
	}
	return encodeExtJSON(normalized)
}

// mergeRequirementInitiationExt edits the registration fields of a stored
// requirement whose template has initiation. Only initiation keys of the
// stored ext_json are replaced (a cleared optional field is removed); values
// written back by action items are kept as they are. The merged document is
// then checked against the full schema version of the record.
func mergeRequirementInitiationExt(ctx context.Context, doc *SchemaDocument, cfg *ProcessTemplateConfig, item *odm_model.ProjectRequirement, input RequirementInput) (string, error) {
	if doc == nil {
		return buildRequirementExt(ctx, nil, nil, item.RequirementTypeID, input)
	}
	initDoc, err := initiationDocument(doc, cfg)
	if err != nil {
		return "", err
	}
	values, err := requirementInitiationValues(doc, initDoc, item.RequirementTypeID, input)
	if err != nil {
		return "", err
	}
	normalized, err := initDoc.ValidateData(values)
	if err != nil {
		return "", err
	}
	stored := map[string]any{}
	if strings.TrimSpace(item.ExtJSON) != "" {
		dec := json.NewDecoder(strings.NewReader(item.ExtJSON))
		dec.UseNumber()
		if err := dec.Decode(&stored); err != nil {
			return "", fieldConfigError(fmt.Errorf("requirement ext_json: %w", err))
		}
		if stored == nil {
			stored = map[string]any{}
		}
	}
	for _, field := range initDoc.Fields {
		if value, ok := normalized[field.Key]; ok {
			stored[field.Key] = value
		} else {
			delete(stored, field.Key)
		}
	}
	merged, err := doc.ValidateData(stored)
	if err != nil {
		return "", err
	}
	return encodeExtJSON(merged)
}

// activeRequirementSchema returns the schema new requirements of the category
// use, or nil and version 0 when the category has no active schema yet. When
// an active version is configured but cannot be loaded (missing, unpublished
// or unparsable) it returns an error, so the save fails instead of silently
// storing version 0.
func activeRequirementSchema(ctx context.Context, categoryID int64) (*SchemaDocument, int, error) {
	doc, version, err := LoadActiveSchema(ctx, odm_model.SchemaObjectRequirement, categoryID)
	if errors.Is(err, ErrSchemaNotActive) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fieldConfigError(fmt.Errorf("读取工作事项分类 Schema 失败：%w", err))
	}
	return doc, version, nil
}

// RequirementSchemaDocument returns the schema version stored on the record,
// including a disabled version, or nil for version 0.
func RequirementSchemaDocument(ctx context.Context, item *odm_model.ProjectRequirement) (*SchemaDocument, error) {
	if item == nil || item.SchemaVersion <= 0 || item.RequirementTypeID <= 0 {
		return nil, nil
	}
	doc, _, err := LoadSchemaDocument(ctx, odm_model.SchemaObjectRequirement, item.RequirementTypeID, item.SchemaVersion)
	if err != nil {
		return nil, err
	}
	return doc, nil
}

// normalizeRequirementCommon checks priority and expected completion date.
// An empty priority keeps previous (or normal for a new record).
func normalizeRequirementCommon(input RequirementInput, previousPriority string) (string, time.Time, error) {
	priority := strings.TrimSpace(input.Priority)
	if priority == "" {
		priority = previousPriority
	}
	if priority == "" {
		priority = odm_model.RequirementPriorityNormal
	}
	if !odm_model.IsValidRequirementPriority(priority) {
		return "", time.Time{}, fmt.Errorf("需求优先级不正确")
	}
	expected, err := ParseDate(input.ExpectedCompletionDate)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("期望完成日期格式不正确，请使用 YYYY-MM-DD")
	}
	return priority, expected, nil
}

// decodeRequirementExt decodes stored ext_json for display and form values.
func decodeRequirementExt(raw string) map[string]any {
	values := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return values
	}
	if err := json.Unmarshal([]byte(raw), &values); err != nil {
		return map[string]any{}
	}
	return values
}

// RequirementExtFormSection is the extension field block of one category on
// the requirement form.
type RequirementExtFormSection struct {
	CategoryID    int64
	CategoryName  string
	SchemaVersion int
	Fields        []*SchemaFormField
	// LoadError is set when the category's active version is configured but
	// cannot be loaded; saving such a requirement is rejected.
	LoadError string
	// Initiation is set when the category's template fixes the registration
	// fields (V2.18): Fields then lists only those, in initiation order.
	Initiation bool
}

// CardTitle is the heading of the extension card while this block is shown.
func (s *RequirementExtFormSection) CardTitle() string {
	if s != nil && s.Initiation {
		return "发起"
	}
	return "分类扩展字段"
}

// requirementFormDocument returns the document a requirement form renders:
// the registration fields when the template has initiation, otherwise the
// whole schema version.
func requirementFormDocument(doc *SchemaDocument, initiation *ProcessTemplateConfig) (*SchemaDocument, error) {
	if initiation == nil {
		return doc, nil
	}
	return initiationDocument(doc, initiation)
}

// requirementFormFields builds the view models with the category prefix and
// IDs unique per category, so several category blocks can be on one page.
func requirementFormFields(doc *SchemaDocument, categoryID int64, values map[string]any, errs FieldErrors) []*SchemaFormField {
	fields := doc.FormFields(RequirementExtPrefix(categoryID), values, errs)
	for _, field := range fields {
		field.ID = fmt.Sprintf("odm-req-ext-%d-%s", categoryID, strings.ReplaceAll(field.Key, "_", "-"))
	}
	return fields
}

// RequirementExtFormForEdit returns the block of the version stored on the
// record. posted holds the submitted form after a failed save; otherwise the
// stored values are shown.
func RequirementExtFormForEdit(ctx context.Context, item *odm_model.ProjectRequirement, posted url.Values, errs FieldErrors) (*RequirementExtFormSection, error) {
	doc, err := RequirementSchemaDocument(ctx, item)
	if err != nil || doc == nil {
		return nil, err
	}
	initiation, err := storedRequirementInitiation(ctx, item)
	if err != nil {
		return nil, err
	}
	formDoc, err := requirementFormDocument(doc, initiation)
	if err != nil {
		return nil, err
	}
	values := decodeRequirementExt(item.ExtJSON)
	if posted != nil {
		values = formDoc.ReadForm(posted, RequirementExtPrefix(item.RequirementTypeID))
	}
	return &RequirementExtFormSection{
		CategoryID: item.RequirementTypeID, CategoryName: item.RequirementType, SchemaVersion: item.SchemaVersion,
		Fields: requirementFormFields(formDoc, item.RequirementTypeID, values, errs), Initiation: initiation != nil,
	}, nil
}

// RequirementExtFormsForNew returns one block per enabled category that has an
// active schema. Values and errors are only applied to the selected category.
func RequirementExtFormsForNew(ctx context.Context, types []*odm_model.RequirementType, selectedID int64, posted url.Values, errs FieldErrors, fill *SchemaFillContext) ([]*RequirementExtFormSection, error) {
	sections := make([]*RequirementExtFormSection, 0)
	for _, typ := range types {
		if typ.ID <= 0 || typ.Status != "enabled" || typ.ActiveSchemaVersion <= 0 {
			continue
		}
		doc, version, err := activeRequirementSchema(ctx, typ.ID)
		if err != nil {
			// A configured but unreadable version is a configuration fault, not
			// "no schema": show it on the form; the save is rejected as well.
			sections = append(sections, &RequirementExtFormSection{
				CategoryID: typ.ID, CategoryName: typ.Name, SchemaVersion: typ.ActiveSchemaVersion, LoadError: err.Error(),
			})
			continue
		}
		if doc == nil {
			continue
		}
		// V2.18: the category's active template decides the registration
		// fields; a template bound to another schema version is a fault.
		formDoc, initiation, err := newRequirementFormDocument(ctx, typ.ID, doc, version)
		if err != nil {
			sections = append(sections, &RequirementExtFormSection{
				CategoryID: typ.ID, CategoryName: typ.Name, SchemaVersion: version, LoadError: err.Error(),
				Initiation: initiation != nil,
			})
			continue
		}
		values, fieldErrs := map[string]any{}, FieldErrors(nil)
		if typ.ID == selectedID {
			if posted != nil {
				values = formDoc.ReadForm(posted, RequirementExtPrefix(typ.ID))
			}
			fieldErrs = errs
		}
		if posted == nil && fill != nil {
			for key, value := range PreviewSchemaDefaults(ctx, fill, formDoc) {
				if _, exists := values[key]; !exists {
					values[key] = value
				}
			}
		}
		sections = append(sections, &RequirementExtFormSection{
			CategoryID: typ.ID, CategoryName: typ.Name, SchemaVersion: version,
			Fields: requirementFormFields(formDoc, typ.ID, values, fieldErrs), Initiation: initiation != nil,
		})
	}
	return sections, nil
}

// newRequirementFormDocument returns the form document of a new requirement
// of the category and the active template's initiation, if any. When the
// template has initiation but is bound to another schema version, the
// initiation is still returned with a configuration error, so the block
// keeps the 「发起」 title while showing the fault.
func newRequirementFormDocument(ctx context.Context, categoryID int64, doc *SchemaDocument, version int) (*SchemaDocument, *ProcessTemplateConfig, error) {
	tpl, err := odm_model.GetActiveRequirementProcessTemplate(ctx, categoryID)
	if err != nil {
		return nil, nil, err
	}
	initiation, err := requirementTemplateInitiation(tpl, version)
	if err != nil {
		if cfg, parseErr := ParseProcessTemplateConfig(tpl.ConfigJSON); parseErr == nil && cfg.HasInitiation() {
			return nil, cfg, err
		}
		return nil, nil, err
	}
	formDoc, err := requirementFormDocument(doc, initiation)
	if err != nil {
		return nil, initiation, err
	}
	return formDoc, initiation, nil
}

// RequirementExtValue is one extension field shown on the detail page.
type RequirementExtValue struct {
	Label string
	Value string
	// Link is set for a url field with a valid http(s) value; the shared
	// template odm/schema/value shows it as a link.
	Link string
	// Source is the title of the action item that writes the field back,
	// set only for result fields of a template with initiation (V2.18).
	Source string
}

// RequirementExtView is the read-only extension block of a requirement.
type RequirementExtView struct {
	SchemaVersion int
	// Initiation is set when the requirement's first-round template fixes
	// the registration fields: they come first in initiation order, then the
	// result fields in schema order with their source action item.
	Initiation bool
	Fields     []*RequirementExtValue
	// Error is set when the stored schema version cannot be read; the page
	// still renders the common fields.
	Error string
}

// RequirementExtForDisplay renders the stored values with the record's own
// schema version: option labels instead of values, 是/否 for booleans.
func RequirementExtForDisplay(ctx context.Context, item *odm_model.ProjectRequirement) *RequirementExtView {
	view := &RequirementExtView{SchemaVersion: item.SchemaVersion}
	if item.SchemaVersion <= 0 {
		return view
	}
	doc, err := RequirementSchemaDocument(ctx, item)
	if err != nil {
		view.Error = err.Error()
		return view
	}
	if doc == nil {
		view.Error = FieldConfigErrorMessage
		return view
	}
	values := decodeRequirementExt(item.ExtJSON)
	// V2.18: an unreadable template only loses the grouping; the values are
	// still shown with the record's own schema version.
	var cfg *ProcessTemplateConfig
	if tpl, err := storedRequirementTemplate(ctx, item); err == nil && tpl != nil {
		if parsed, err := ParseProcessTemplateConfig(tpl.ConfigJSON); err == nil && parsed.HasInitiation() {
			cfg = parsed
		}
	}
	if cfg == nil {
		for _, field := range doc.Fields {
			view.Fields = append(view.Fields, newRequirementExtValue(field, values[field.Key]))
		}
		return view
	}
	view.Initiation = true
	shown := map[string]bool{}
	for _, entry := range cfg.Initiation.Fields {
		if entry == nil || shown[entry.Key] {
			continue
		}
		field := doc.Field(entry.Key)
		if field == nil {
			continue
		}
		shown[field.Key] = true
		view.Fields = append(view.Fields, newRequirementExtValue(field, values[field.Key]))
	}
	for _, field := range doc.Fields {
		if shown[field.Key] {
			continue
		}
		row := newRequirementExtValue(field, values[field.Key])
		if owner := cfg.ResultFieldItem(field.Key); owner != nil {
			row.Source = owner.Title
		}
		view.Fields = append(view.Fields, row)
	}
	return view
}

func requirementExtDisplayValue(field *SchemaField, value any) string {
	if isEmptySchemaValue(value) {
		return ""
	}
	optionLabel := func(v string) string {
		for _, option := range field.Options {
			if option.Value == v {
				return option.Label
			}
		}
		return v
	}
	switch field.Control {
	case SchemaControlBoolean:
		if b, ok := value.(bool); ok {
			if b {
				return "是"
			}
			return "否"
		}
	case SchemaControlSelect:
		return optionLabel(schemaDisplayString(value))
	case SchemaControlMultiSelect:
		list, err := schemaStringList(value)
		if err != nil {
			return schemaDisplayString(value)
		}
		labels := make([]string, 0, len(list))
		for _, item := range list {
			labels = append(labels, optionLabel(item))
		}
		return strings.Join(labels, "、")
	case SchemaControlDatetime:
		text := schemaDisplayString(value)
		if parsed, err := time.Parse(time.RFC3339, text); err == nil {
			return parsed.In(time.Local).Format("2006-01-02 15:04")
		}
		return text
	case SchemaControlNumber:
		if field.Unit != "" {
			return schemaDisplayString(value) + " " + field.Unit
		}
	}
	return schemaDisplayString(value)
}

// schemaExtLink returns the link of a url field value, or "" when the field
// is not a link or the stored value is not a valid http(s) address.
func schemaExtLink(field *SchemaField, value any) string {
	if field == nil || field.Control != SchemaControlURL {
		return ""
	}
	text, ok := value.(string)
	if !ok || !IsSchemaURL(strings.TrimSpace(text)) {
		return ""
	}
	return strings.TrimSpace(text)
}

func newRequirementExtValue(field *SchemaField, value any) *RequirementExtValue {
	return &RequirementExtValue{Label: field.Label, Value: requirementExtDisplayValue(field, value), Link: schemaExtLink(field, value)}
}

// requirementChangeFieldLabels names the requirement fields in the change log.
var requirementChangeFieldLabels = map[string]string{
	"RequirementCode": "工作事项编号", "CustomerID": "客户", "ProjectID": "机会点", "ProductVersionID": "产品版本",
	"Title": "工作事项标题", "Description": "工作事项描述", "DescriptionFormat": "描述格式", "ExpectedResult": "预期结果",
	"AcceptanceCriteria": "验收标准", "RequirementType": "工作事项分类", "RequirementTypeID": "工作事项分类 ID",
	"SchemaVersion": "配置版本", "ExtJSON": "填写内容", "Priority": "优先级",
	"ExpectedCompletionAt": "期望完成日期", "OwnerID": "负责人", "Status": "工作事项状态",
	"InternalReviewStatus": "内部评审状态", "CustomerConfirmStatus": "客户确认状态", "SourceType": "工作事项来源",
	"SourceMailMessageID": "来源邮件", "SourceNote": "来源说明", "IsApproved": "审批状态", "CreatedBy": "创建人",
	"linked_lead_ids": "关联线索",
}

// RequirementChangeEntry is one change record shown on the detail page.
type RequirementChangeEntry struct {
	CreatedAt    time.Time
	OperatorName string
	Operation    string
	Fields       []string
}

// ListRequirementChanges returns the latest change records of a requirement
// (create, edit, lead links) with field names in Chinese. Records follow the
// generic change-history retention.
func ListRequirementChanges(ctx context.Context, requirementID int64, limit int) ([]*RequirementChangeEntry, error) {
	records, _, err := odm_model.ListBusinessChangeRecords(ctx, odm_model.BusinessChangeListOptions{
		BusinessType: "requirement", BusinessID: requirementID, Page: 1, PageSize: limit,
	})
	if err != nil {
		return nil, err
	}
	entries := make([]*RequirementChangeEntry, 0, len(records))
	for _, record := range records {
		entry := &RequirementChangeEntry{CreatedAt: record.CreatedAt, OperatorName: record.OperatorName}
		switch record.Operation {
		case odm_model.BusinessChangeCreate:
			entry.Operation = "创建"
		case odm_model.BusinessChangeDelete:
			entry.Operation = "删除"
		default:
			entry.Operation = "修改"
		}
		if entry.OperatorName == "" {
			entry.OperatorName = "系统"
		}
		if record.Operation != odm_model.BusinessChangeCreate {
			changed := map[string]json.RawMessage{}
			if err := json.Unmarshal([]byte(record.ChangedFields), &changed); err == nil {
				for name := range changed {
					if name == "UpdatedBy" {
						continue
					}
					label := requirementChangeFieldLabels[name]
					if label == "" {
						label = name
					}
					entry.Fields = append(entry.Fields, label)
				}
				sort.Strings(entry.Fields)
			}
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// recordRequirementUpdate writes the field-level history of an edit.
func recordRequirementUpdate(ctx context.Context, doer *user_model.User, before, after *odm_model.ProjectRequirement) error {
	return RecordBusinessChange(ctx, BusinessChangeRequest{
		BusinessType: "requirement",
		BusinessID:   after.ID,
		Operation:    odm_model.BusinessChangeUpdate,
		Operator:     doer,
		TraceID:      NewApprovalTraceID(),
		Before:       before,
		After:        after,
	})
}
