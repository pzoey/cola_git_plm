// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// T07 action item templates (PRD §26.2–26.5, SDD §26.1–26.6).
//
// A template version belongs to one requirement category and lists action
// items. Each item names a target, a default assignee rule (with a
// free-text suggested role), plan offsets in days, its order, start
// conditions on requirement fields and two groups of completion fields (task
// fields and requirement fields). The administrator writes the items as JSON;
// saving resolves every reference through the T02 field catalog and stores
// the normalized form with label, source and type snapshots. Published
// versions are immutable.

// Default assignee rules of an action item.
const (
	ProcessAssigneeRequirementOwner = "requirement_owner"
	ProcessAssigneeCreator          = "creator"
	ProcessAssigneeUser             = "user"
)

const (
	processMaxItems      = 30
	processMaxConditions = 10
	processMaxFields     = 20
	processMaxOffsetDays = 365
	processMaxConfigSize = 64 * 1024
)

var processItemKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,63}$`)

// processEditableTaskCommon and processEditableRequirementCommon are the
// common columns a completion form may write; extension fields are always
// editable. Identity, status and creation columns are never written here.
var (
	processEditableTaskCommon        = map[string]bool{"result_text": true}
	processEditableRequirementCommon = map[string]bool{
		"expected_result": true, "acceptance_criteria": true, "expected_completion_at": true, "priority": true,
	}
)

// ProcessCondition is one start condition: a single requirement field, an
// operator from the type whitelist and a comparison value (none for
// is_empty / is_not_empty). Label, Source and FieldType are snapshots taken
// when the template is saved (SDD §26.2).
type ProcessCondition struct {
	Key       string `json:"field"`
	Label     string `json:"label,omitempty"`
	Source    string `json:"source,omitempty"`
	FieldType string `json:"field_type,omitempty"`
	Operator  string `json:"operator"`
	Value     any    `json:"value,omitempty"`
}

// Text describes the condition for templates.
func (c *ProcessCondition) Text() string { return ProcessConditionText(c) }

// ProcessFieldRef is one completion field. In the authored JSON it may be
// written as the bare field key.
type ProcessFieldRef struct {
	Key       string `json:"key"`
	Label     string `json:"label,omitempty"`
	Source    string `json:"source,omitempty"`
	FieldType string `json:"field_type,omitempty"`
}

// UnmarshalJSON accepts "key" or {"key": ...}.
func (r *ProcessFieldRef) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '"' {
		var key string
		if err := json.Unmarshal(data, &key); err != nil {
			return err
		}
		*r = ProcessFieldRef{Key: key}
		return nil
	}
	type plain ProcessFieldRef
	var value plain
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&value); err != nil {
		return err
	}
	*r = ProcessFieldRef(value)
	return nil
}

// ProcessItem is one action item of a template version.
type ProcessItem struct {
	Key                string             `json:"key"`
	Title              string             `json:"title"`
	TaskType           string             `json:"task_type,omitempty"`
	Target             *ProcessTaskTarget `json:"target,omitempty"`
	TaskTypeID         int64              `json:"task_type_id,omitempty"`
	TaskTypeName       string             `json:"task_type_name,omitempty"`
	TaskSchemaVersion  int                `json:"task_schema_version,omitempty"`
	WorkGoal           string             `json:"work_goal,omitempty"`
	AcceptanceCriteria string             `json:"acceptance_criteria,omitempty"`
	SuggestedRole      string             `json:"suggested_role,omitempty"`
	// Assignee is the default assignee rule; AssigneeUserID is used by the
	// "user" rule. The creator may still change the assignee per requirement.
	Assignee                  string              `json:"assignee,omitempty"`
	AssigneeUserID            int64               `json:"assignee_user_id,omitempty"`
	StartOffsetDays           int                 `json:"start_offset_days"`
	DueOffsetDays             int                 `json:"due_offset_days"`
	SortOrder                 int                 `json:"sort_order"`
	StartConditions           []*ProcessCondition `json:"start_conditions"`
	CompleteTaskFields        []*ProcessFieldRef  `json:"complete_task_fields"`
	CompleteRequirementFields []*ProcessFieldRef  `json:"complete_requirement_fields"`
}

// ProcessInitiationField is one field the requester fills when registering
// the requirement (V2.18 固定发起). Required decides the form and the save;
// it must be true for every key in the schema's global required list.
type ProcessInitiationField struct {
	Key      string `json:"key"`
	Required bool   `json:"required"`
}

// ProcessInitiation lists the registration fields in form order. Fields
// written back by action items (complete_requirement_fields) are results and
// never part of it.
type ProcessInitiation struct {
	Fields []*ProcessInitiationField `json:"fields"`
}

// ProcessTemplateConfig is the content of one template version. Initiation
// is optional: nil (absent or null in JSON) keeps the full-schema behavior of
// earlier versions, and is omitted again when marshaled, so stored V1
// content round-trips unchanged.
type ProcessTemplateConfig struct {
	Name       string             `json:"name"`
	Initiation *ProcessInitiation `json:"initiation,omitempty"`
	Items      []*ProcessItem     `json:"items"`
}

// HasInitiation reports whether the version fixes the registration fields.
func (c *ProcessTemplateConfig) HasInitiation() bool {
	return c != nil && c.Initiation != nil
}

// InitiationField returns the registration field with the key, or nil.
func (c *ProcessTemplateConfig) InitiationField(key string) *ProcessInitiationField {
	if !c.HasInitiation() {
		return nil
	}
	for _, field := range c.Initiation.Fields {
		if field != nil && field.Key == key {
			return field
		}
	}
	return nil
}

// ResultFieldItem returns the action item whose completion writes back the
// requirement extension field, or nil.
func (c *ProcessTemplateConfig) ResultFieldItem(key string) *ProcessItem {
	if c == nil {
		return nil
	}
	for _, item := range c.Items {
		if item == nil {
			continue
		}
		for _, ref := range item.CompleteRequirementFields {
			if ref != nil && ref.Key == key && ref.Source == FieldSourceExtension {
				return item
			}
		}
	}
	return nil
}

// Item returns the item with the key, or nil.
func (c *ProcessTemplateConfig) Item(key string) *ProcessItem {
	if c == nil {
		return nil
	}
	for _, item := range c.Items {
		if item.Key == key {
			return item
		}
	}
	return nil
}

// ProcessTaskConfig is the snapshot stored on a generated task: the start
// and completion configuration it executes with, independent of later
// template versions (SDD §26.5).
type ProcessTaskConfig struct {
	Target                    *ProcessTaskTarget  `json:"target,omitempty"`
	TemplateVersion           int                 `json:"template_version"`
	ItemKey                   string              `json:"item_key"`
	Title                     string              `json:"title"`
	RequirementSchemaVersion  int                 `json:"requirement_schema_version"`
	TaskSchemaVersion         int                 `json:"task_schema_version"`
	StartConditions           []*ProcessCondition `json:"start_conditions"`
	CompleteTaskFields        []*ProcessFieldRef  `json:"complete_task_fields"`
	CompleteRequirementFields []*ProcessFieldRef  `json:"complete_requirement_fields"`
}

// ParseProcessTaskConfig decodes a task snapshot; empty means a manual task.
func ParseProcessTaskConfig(raw string) (*ProcessTaskConfig, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	cfg := new(ProcessTaskConfig)
	if err := json.Unmarshal([]byte(raw), cfg); err != nil {
		return nil, fmt.Errorf("任务的行动项配置快照无法解析：%w", err)
	}
	return cfg, nil
}

// ParseProcessTemplateConfig decodes a stored (normalized) template version.
func ParseProcessTemplateConfig(raw string) (*ProcessTemplateConfig, error) {
	cfg := new(ProcessTemplateConfig)
	if strings.TrimSpace(raw) == "" {
		return cfg, nil
	}
	if err := json.Unmarshal([]byte(raw), cfg); err != nil {
		return nil, fmt.Errorf("行动项模板内容无法解析：%w", err)
	}
	return cfg, nil
}

// EmptyProcessTemplateJSON is the content of a new draft.
const EmptyProcessTemplateJSON = `{
  "name": "",
  "items": []
}`

// NormalizeProcessTemplateConfig parses the authored JSON and checks every
// item against the field catalogs (SDD §26.2–26.3): the task category exists
// and is enabled if configured for a legacy item; condition fields exist in the requirement category catalog
// with a whitelisted operator and a valid value, completion fields exist in
// the task or requirement catalog and are editable. It returns the
// normalized config and the requirement schema version it was checked
// against. Problems are returned together as SchemaErrors.
func NormalizeProcessTemplateConfig(ctx context.Context, requirementTypeID int64, raw string) (*ProcessTemplateConfig, int, error) {
	return normalizeProcessTemplateConfigAt(ctx, requirementTypeID, 0, raw)
}

// normalizeProcessTemplateConfigAt is NormalizeProcessTemplateConfig against
// a given requirement schema version; 0 means the category's active version.
// Initialization files use it to check a template against the schema version
// they install, whatever version is active.
func normalizeProcessTemplateConfigAt(ctx context.Context, requirementTypeID int64, requirementSchemaVersion int, raw string) (*ProcessTemplateConfig, int, error) {
	if len(raw) > processMaxConfigSize {
		return nil, 0, SchemaErrors{fmt.Sprintf("模板内容不能超过 %d 字节", processMaxConfigSize)}
	}
	cfg := new(ProcessTemplateConfig)
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(cfg); err != nil {
		return nil, 0, SchemaErrors{"模板内容不是合法的 JSON 或含有不支持的字段：" + err.Error()}
	}
	if dec.More() {
		return nil, 0, SchemaErrors{"模板内容只能包含一个 JSON 对象"}
	}
	requirementCatalog, err := GetRequirementFieldCatalog(ctx, requirementTypeID, requirementSchemaVersion)
	if err != nil {
		return nil, 0, SchemaErrors{"读取工作事项分类字段目录失败：" + err.Error()}
	}
	errs := SchemaErrors{}
	cfg.Name = strings.TrimSpace(cfg.Name)
	if utf8.RuneCountInString(cfg.Name) > 100 {
		errs = append(errs, "模板名称不能超过 100 字")
	}
	if len(cfg.Items) > processMaxItems {
		errs = append(errs, fmt.Sprintf("行动项不能超过 %d 个", processMaxItems))
	}
	seen := map[string]bool{}
	for index, item := range cfg.Items {
		if item == nil {
			errs = append(errs, fmt.Sprintf("第 %d 个行动项为空", index+1))
			continue
		}
		label := fmt.Sprintf("第 %d 个行动项", index+1)
		item.Key = strings.TrimSpace(item.Key)
		if !processItemKeyPattern.MatchString(item.Key) {
			errs = append(errs, label+"的 key 须以小写字母开头，只含小写字母、数字和下划线，长度 2–64")
		} else if seen[item.Key] {
			errs = append(errs, fmt.Sprintf("行动项 key %q 重复", item.Key))
		}
		seen[item.Key] = true
		if item.Key != "" {
			label = fmt.Sprintf("行动项 %q", item.Key)
		}
		item.SortOrder = (index + 1) * 10
		errs = append(errs, normalizeProcessItem(ctx, requirementCatalog, item, label)...)
	}
	if cfg.Initiation != nil {
		errs = append(errs, normalizeProcessInitiation(ctx, requirementTypeID, requirementCatalog, cfg)...)
	}
	if len(errs) > 0 {
		return nil, 0, errs
	}
	return cfg, requirementCatalog.SchemaVersion, nil
}

// normalizeProcessInitiation checks the optional registration fields
// (V2.18). It runs only when the template has initiation, after the items
// were normalized, so templates without it (including V1 with a field
// written back by two items) save and publish exactly as before:
//   - every key is an extension field of the bound schema version, listed once;
//   - no extension field is both a registration field and a result field
//     (complete_requirement_fields), or a result field of two items;
//   - the schema's global required keys are registration fields marked
//     required, and never result fields;
//   - result fields have no auto-fill, so registering never pre-fills them.
func normalizeProcessInitiation(ctx context.Context, requirementTypeID int64, catalog *FieldCatalog, cfg *ProcessTemplateConfig) SchemaErrors {
	errs := SchemaErrors{}
	if cfg.Initiation.Fields == nil {
		cfg.Initiation.Fields = []*ProcessInitiationField{}
	}
	var doc *SchemaDocument
	if catalog.SchemaVersion > 0 {
		loaded, _, err := LoadSchemaDocument(ctx, odm_model.SchemaObjectRequirement, requirementTypeID, catalog.SchemaVersion)
		if err != nil {
			return append(errs, fmt.Sprintf("发起字段：读取工作事项分类 Schema v%d 失败：%s", catalog.SchemaVersion, err.Error()))
		}
		doc = loaded
	}
	if len(cfg.Initiation.Fields) > processMaxFields {
		errs = append(errs, fmt.Sprintf("发起字段不能超过 %d 个", processMaxFields))
	}

	// Result fields: extension fields written back by an action item.
	resultOwner := map[string]string{}
	for _, item := range cfg.Items {
		if item == nil {
			continue
		}
		for _, ref := range item.CompleteRequirementFields {
			if ref == nil {
				continue
			}
			entry := catalog.Field(ref.Key)
			if entry == nil || entry.Source != FieldSourceExtension {
				continue
			}
			if owner, ok := resultOwner[ref.Key]; ok && owner != item.Key {
				errs = append(errs, fmt.Sprintf("工作事项字段 %q 同时由行动项 %q 和 %q 回填；有发起字段时每个结果字段只能由一个行动项回填", ref.Key, owner, item.Key))
				continue
			}
			resultOwner[ref.Key] = item.Key
		}
	}

	seen := map[string]bool{}
	for i, field := range cfg.Initiation.Fields {
		if field == nil {
			errs = append(errs, fmt.Sprintf("第 %d 个发起字段为空", i+1))
			continue
		}
		field.Key = strings.TrimSpace(field.Key)
		if seen[field.Key] {
			errs = append(errs, fmt.Sprintf("发起字段 %q 重复", field.Key))
			continue
		}
		seen[field.Key] = true
		entry := catalog.Field(field.Key)
		if entry == nil {
			errs = append(errs, fmt.Sprintf("发起字段 %q 不在该工作事项分类的字段目录中（Schema v%d）", field.Key, catalog.SchemaVersion))
			continue
		}
		if entry.Source != FieldSourceExtension || doc == nil || doc.Field(field.Key) == nil {
			errs = append(errs, fmt.Sprintf("发起字段 %q（%s）只能是工作事项分类 Schema 的扩展字段，公共字段和只读判定不能列入", field.Key, entry.Label))
			continue
		}
		if owner, ok := resultOwner[field.Key]; ok {
			errs = append(errs, fmt.Sprintf("工作事项字段 %q 已由行动项 %q 回填，是执行结果，不能同时列为发起字段", field.Key, owner))
		}
	}

	if doc != nil {
		for _, field := range doc.Fields {
			if owner, ok := resultOwner[field.Key]; ok {
				if field.Required {
					errs = append(errs, fmt.Sprintf("工作事项字段 %q 由行动项 %q 回填，是执行结果，不能列入 Schema 全局 required", field.Key, owner))
				}
				if field.AutoFill {
					errs = append(errs, fmt.Sprintf("工作事项字段 %q 由行动项 %q 回填，是执行结果，不能配置默认填入", field.Key, owner))
				}
				continue
			}
			if !field.Required {
				continue
			}
			initiation := cfg.InitiationField(field.Key)
			switch {
			case initiation == nil:
				errs = append(errs, fmt.Sprintf("工作事项字段 %q 在 Schema 全局 required 中，必须列入发起字段并标为必填", field.Key))
			case !initiation.Required:
				errs = append(errs, fmt.Sprintf("工作事项字段 %q 在 Schema 全局 required 中，发起字段里也必须标为必填（required: true）", field.Key))
			}
		}
	}
	return errs
}

func normalizeProcessItem(ctx context.Context, requirementCatalog *FieldCatalog, item *ProcessItem, label string) SchemaErrors {
	errs := SchemaErrors{}
	item.Title = strings.TrimSpace(item.Title)
	if item.Title == "" || utf8.RuneCountInString(item.Title) > 100 {
		errs = append(errs, label+"的标题不能为空且不超过 100 字")
	}
	item.WorkGoal = strings.TrimSpace(item.WorkGoal)
	item.AcceptanceCriteria = strings.TrimSpace(item.AcceptanceCriteria)
	item.SuggestedRole = strings.TrimSpace(item.SuggestedRole)
	if utf8.RuneCountInString(item.WorkGoal) > 2000 || utf8.RuneCountInString(item.AcceptanceCriteria) > 2000 {
		errs = append(errs, label+"的工作目标、完成标准不能超过 2000 字")
	}
	if utf8.RuneCountInString(item.SuggestedRole) > 100 {
		errs = append(errs, label+"的建议角色不能超过 100 字")
	}

	// New action definitions have no independent task category. A task
	// category remains readable for historical templates/snapshots.
	var taskCatalog *FieldCatalog
	item.TaskType = strings.TrimSpace(item.TaskType)
	target, targetErr := normalizeProcessTaskTarget(item.Target)
	if targetErr != nil {
		errs = append(errs, label+"："+targetErr.Error())
	} else if target.Field != "" {
		field := requirementCatalog.Field(target.Field)
		if field == nil || field.Source != FieldSourceExtension ||
			(field.Type != SchemaControlNumber && field.Type != SchemaControlText && field.Type != SchemaControlSelect) {
			errs = append(errs, label+"的目标字段须是事项 Schema 中存放单条记录 ID 的字段")
		}
	}
	if targetErr == nil && (item.Target != nil || item.TaskType == "") {
		item.Target = target
	}
	if targetErr == nil && target.Action != "" && item.TaskType != "" {
		errs = append(errs, label+"使用单据办理动作时不应再填写独立任务分类")
	}
	if item.TaskType == "" {
		item.TaskTypeID, item.TaskTypeName, item.TaskSchemaVersion = 0, "", 0
		taskCatalog = &FieldCatalog{
			ObjectType:   odm_model.SchemaObjectTask,
			CategoryName: "行动项",
			Fields:       []*FieldCatalogEntry{{Key: "result_text", Label: "执行结果", Type: SchemaControlTextarea, Source: FieldSourceCommon}},
		}
	} else {
		taskType, err := odm_model.GetTaskTypeByCode(ctx, item.TaskType)
		switch {
		case err != nil:
			errs = append(errs, label+"读取任务分类失败："+err.Error())
		case taskType == nil:
			errs = append(errs, fmt.Sprintf("%s的任务分类 %q 不存在", label, item.TaskType))
		case !taskType.Enabled:
			errs = append(errs, fmt.Sprintf("%s的任务分类 %q 已停用", label, item.TaskType))
		default:
			item.TaskTypeID, item.TaskTypeName = taskType.ID, taskType.Name
			taskCatalog, err = GetFieldCatalog(ctx, odm_model.SchemaObjectTask, taskType.ID, 0)
			if err != nil {
				errs = append(errs, label+"读取任务分类字段目录失败："+err.Error())
			} else {
				item.TaskSchemaVersion = taskCatalog.SchemaVersion
			}
		}
	}

	// Default assignee rule.
	item.Assignee = strings.TrimSpace(item.Assignee)
	if item.Assignee == "" {
		item.Assignee = ProcessAssigneeRequirementOwner
	}
	switch item.Assignee {
	case ProcessAssigneeRequirementOwner, ProcessAssigneeCreator:
		item.AssigneeUserID = 0
	case ProcessAssigneeUser:
		if item.AssigneeUserID <= 0 {
			errs = append(errs, label+"的默认负责人规则为 user 时须填写 assignee_user_id")
		} else if user, err := user_model.GetUserByID(ctx, item.AssigneeUserID); err != nil || !user.IsActive || user.ProhibitLogin || user.IsOrganization() {
			errs = append(errs, fmt.Sprintf("%s的默认负责人 #%d 不是可用的用户", label, item.AssigneeUserID))
		}
	default:
		errs = append(errs, fmt.Sprintf("%s的默认负责人规则 %q 不支持，可用 requirement_owner、creator、user", label, item.Assignee))
	}

	if item.StartOffsetDays < 0 || item.StartOffsetDays > processMaxOffsetDays || item.DueOffsetDays < 0 || item.DueOffsetDays > processMaxOffsetDays {
		errs = append(errs, fmt.Sprintf("%s的计划偏移天数须在 0–%d 之间", label, processMaxOffsetDays))
	} else if item.DueOffsetDays < item.StartOffsetDays {
		errs = append(errs, label+"的截止偏移不能早于开始偏移")
	}

	// Start conditions on requirement fields.
	if item.StartConditions == nil {
		item.StartConditions = []*ProcessCondition{}
	}
	if len(item.StartConditions) > processMaxConditions {
		errs = append(errs, fmt.Sprintf("%s的启动条件不能超过 %d 个", label, processMaxConditions))
	}
	for i, cond := range item.StartConditions {
		if cond == nil {
			errs = append(errs, fmt.Sprintf("%s的第 %d 个启动条件为空", label, i+1))
			continue
		}
		cond.Key, cond.Operator = strings.TrimSpace(cond.Key), strings.TrimSpace(cond.Operator)
		entry := requirementCatalog.Field(cond.Key)
		if entry == nil {
			errs = append(errs, fmt.Sprintf("%s的启动条件字段 %q 不在该工作事项分类的字段目录中（Schema v%d）", label, cond.Key, requirementCatalog.SchemaVersion))
			continue
		}
		if cond.Operator == OperatorIsEmpty || cond.Operator == OperatorIsNotEmpty {
			cond.Value = nil
		}
		ref := FieldReference{
			ObjectType: odm_model.SchemaObjectRequirement, CategoryID: requirementCatalog.CategoryID,
			SchemaVersion: requirementCatalog.SchemaVersion, Key: entry.Key, Source: entry.Source,
			FieldType: entry.Type, Operator: cond.Operator, Value: cond.Value,
		}
		if _, err := ValidateFieldReferenceInCatalog(requirementCatalog, ref); err != nil {
			errs = append(errs, fmt.Sprintf("%s的启动条件：%s", label, err.Error()))
			continue
		}
		cond.Label, cond.Source, cond.FieldType = entry.Label, entry.Source, entry.Type
	}

	// Completion fields.
	if item.CompleteTaskFields == nil {
		item.CompleteTaskFields = []*ProcessFieldRef{}
	}
	if item.CompleteRequirementFields == nil {
		item.CompleteRequirementFields = []*ProcessFieldRef{}
	}
	if len(item.CompleteTaskFields) > processMaxFields || len(item.CompleteRequirementFields) > processMaxFields {
		errs = append(errs, fmt.Sprintf("%s的完成必填字段每组不能超过 %d 个", label, processMaxFields))
	}
	if taskCatalog != nil {
		errs = append(errs, normalizeProcessFieldRefs(taskCatalog, item.CompleteTaskFields, processEditableTaskCommon, label+"的完成必填任务字段")...)
	}
	errs = append(errs, normalizeProcessFieldRefs(requirementCatalog, item.CompleteRequirementFields, processEditableRequirementCommon, label+"的完成必填工作事项字段")...)
	return errs
}

func normalizeProcessFieldRefs(catalog *FieldCatalog, refs []*ProcessFieldRef, editableCommon map[string]bool, label string) SchemaErrors {
	errs := SchemaErrors{}
	seen := map[string]bool{}
	for i, ref := range refs {
		if ref == nil {
			errs = append(errs, fmt.Sprintf("%s第 %d 项为空", label, i+1))
			continue
		}
		ref.Key = strings.TrimSpace(ref.Key)
		if seen[ref.Key] {
			errs = append(errs, fmt.Sprintf("%s %q 重复", label, ref.Key))
			continue
		}
		seen[ref.Key] = true
		entry := catalog.Field(ref.Key)
		if entry == nil {
			errs = append(errs, fmt.Sprintf("%s %q 不在%s分类「%s」的字段目录中（Schema v%d）", label, ref.Key, SchemaObjectLabel(catalog.ObjectType), catalog.CategoryName, catalog.SchemaVersion))
			continue
		}
		if entry.Source == FieldSourceComputed {
			errs = append(errs, fmt.Sprintf("%s %q（%s）是只读判定，只能用于启动条件，不能回填", label, ref.Key, entry.Label))
			continue
		}
		if entry.Source == FieldSourceCommon && !editableCommon[entry.Key] {
			errs = append(errs, fmt.Sprintf("%s %q（%s）不可在完成时编辑", label, ref.Key, entry.Label))
			continue
		}
		ref.Label, ref.Source, ref.FieldType = entry.Label, entry.Source, entry.Type
	}
	return errs
}

// MarshalProcessTemplateConfig returns the indented JSON stored for a version.
func MarshalProcessTemplateConfig(cfg *ProcessTemplateConfig) (string, error) {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", fmt.Errorf("序列化行动项模板失败：%w", err)
	}
	return string(data), nil
}

func ensureProcessTemplateCategory(ctx context.Context, requirementTypeID int64) (*odm_model.RequirementType, error) {
	typ, err := odm_model.GetRequirementTypeByID(ctx, requirementTypeID)
	if err != nil || typ == nil {
		return nil, fmt.Errorf("工作事项分类不存在")
	}
	return typ, nil
}

// CreateProcessTemplateDraft creates the next version of a category as a
// draft copied from fromVersion (0: the newest version, or an empty
// template). A category has at most one draft at a time.
func CreateProcessTemplateDraft(ctx context.Context, doer *user_model.User, requirementTypeID int64, fromVersion int) (*odm_model.RequirementProcessTemplate, error) {
	if err := ensureSchemaActor(doer); err != nil {
		return nil, err
	}
	if _, err := ensureProcessTemplateCategory(ctx, requirementTypeID); err != nil {
		return nil, err
	}
	var created *odm_model.RequirementProcessTemplate
	err := db.WithTx(ctx, func(ctx context.Context) error {
		versions, err := odm_model.ListRequirementProcessTemplates(ctx, requirementTypeID)
		if err != nil {
			return err
		}
		content := EmptyProcessTemplateJSON
		name := ""
		next := 1
		for _, item := range versions {
			if !item.IsPublished() {
				return fmt.Errorf("该分类已有草稿版本 v%d，请先编辑或删除它", item.Version)
			}
			if item.Version >= next {
				next = item.Version + 1
			}
		}
		source := fromVersion
		if source == 0 {
			source = next - 1
		}
		found := false
		for _, item := range versions {
			if item.Version == source {
				content, name, found = item.ConfigJSON, item.Name, true
			}
		}
		if fromVersion > 0 && !found {
			return fmt.Errorf("来源版本 v%d 不存在", fromVersion)
		}
		created = &odm_model.RequirementProcessTemplate{
			RequirementTypeID: requirementTypeID, Version: next, Name: name,
			Status: odm_model.ProcessTemplateStatusDraft, Enabled: true, ConfigJSON: content,
			CreatedBy: doer.ID, UpdatedBy: doer.ID,
		}
		if _, err := db.GetEngine(ctx).Insert(created); err != nil {
			return fmt.Errorf("创建行动项模板草稿失败：%w", err)
		}
		return nil
	})
	return created, err
}

// SaveProcessTemplateDraft validates and stores the edited content of a draft.
func SaveProcessTemplateDraft(ctx context.Context, doer *user_model.User, requirementTypeID int64, version int, raw, note string) error {
	if err := ensureSchemaActor(doer); err != nil {
		return err
	}
	note, err := checkSchemaNote(note)
	if err != nil {
		return err
	}
	cfg, schemaVersion, err := NormalizeProcessTemplateConfig(ctx, requirementTypeID, raw)
	if err != nil {
		return err
	}
	content, err := MarshalProcessTemplateConfig(cfg)
	if err != nil {
		return err
	}
	affected, err := db.GetEngine(ctx).
		Where("work_item_type_id = ? AND version = ? AND status = ?", requirementTypeID, version, odm_model.ProcessTemplateStatusDraft).
		Cols("name", "config_json", "requirement_schema_version", "note", "updated_by").
		Update(&odm_model.RequirementProcessTemplate{
			Name: cfg.Name, ConfigJSON: content, RequirementSchemaVersion: schemaVersion, Note: note, UpdatedBy: doer.ID,
		})
	if err != nil {
		return fmt.Errorf("保存行动项模板草稿失败：%w", err)
	}
	if affected == 0 {
		return fmt.Errorf("只有草稿版本可以修改；已发布的版本不可覆盖，请新建草稿")
	}
	return nil
}

// PublishProcessTemplate checks the draft again against the current field
// catalogs and publishes it. The newest published, enabled version is the
// one new requirements of the category use.
func PublishProcessTemplate(ctx context.Context, doer *user_model.User, requirementTypeID int64, version int) error {
	if err := ensureSchemaActor(doer); err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		item, err := odm_model.GetRequirementProcessTemplate(ctx, requirementTypeID, version)
		if err != nil {
			return err
		}
		if item == nil {
			return fmt.Errorf("模板版本不存在")
		}
		if item.IsPublished() {
			return fmt.Errorf("版本 v%d 已发布，不能重复发布", version)
		}
		cfg, schemaVersion, err := NormalizeProcessTemplateConfig(ctx, requirementTypeID, item.ConfigJSON)
		if err != nil {
			return err
		}
		if len(cfg.Items) == 0 {
			return SchemaErrors{"至少需要一个行动项才能发布"}
		}
		content, err := MarshalProcessTemplateConfig(cfg)
		if err != nil {
			return err
		}
		affected, err := db.GetEngine(ctx).
			Where("id = ? AND status = ?", item.ID, odm_model.ProcessTemplateStatusDraft).
			Cols("status", "enabled", "config_json", "requirement_schema_version", "name", "published_by", "published_at", "updated_by").
			Update(&odm_model.RequirementProcessTemplate{
				Status: odm_model.ProcessTemplateStatusPublished, Enabled: true, ConfigJSON: content,
				RequirementSchemaVersion: schemaVersion, Name: cfg.Name,
				PublishedBy: doer.ID, PublishedAt: time.Now(), UpdatedBy: doer.ID,
			})
		if err != nil {
			return fmt.Errorf("发布行动项模板失败：%w", err)
		}
		if affected == 0 {
			return fmt.Errorf("模板版本状态已变化，请刷新后重试")
		}
		return nil
	})
}

// SetProcessTemplateEnabled enables or disables a published version.
func SetProcessTemplateEnabled(ctx context.Context, doer *user_model.User, requirementTypeID int64, version int, enabled bool) error {
	if err := ensureSchemaActor(doer); err != nil {
		return err
	}
	affected, err := db.GetEngine(ctx).
		Where("work_item_type_id = ? AND version = ? AND status = ?", requirementTypeID, version, odm_model.ProcessTemplateStatusPublished).
		Cols("enabled", "updated_by").
		Update(&odm_model.RequirementProcessTemplate{Enabled: enabled, UpdatedBy: doer.ID})
	if err != nil {
		return fmt.Errorf("更新模板版本状态失败：%w", err)
	}
	if affected == 0 {
		return fmt.Errorf("只有已发布的版本可以启用或停用")
	}
	return nil
}

// DeleteProcessTemplateDraft deletes a draft; published versions stay.
func DeleteProcessTemplateDraft(ctx context.Context, doer *user_model.User, requirementTypeID int64, version int) error {
	if err := ensureSchemaActor(doer); err != nil {
		return err
	}
	affected, err := db.GetEngine(ctx).
		Where("work_item_type_id = ? AND version = ? AND status = ?", requirementTypeID, version, odm_model.ProcessTemplateStatusDraft).
		Delete(new(odm_model.RequirementProcessTemplate))
	if err != nil {
		return fmt.Errorf("删除模板草稿失败：%w", err)
	}
	if affected == 0 {
		return fmt.Errorf("只有草稿版本可以删除")
	}
	return nil
}

// ProcessTemplateCategoryRow is one requirement category on the admin list.
type ProcessTemplateCategoryRow struct {
	Category      *odm_model.RequirementType
	ActiveVersion int
	ActiveName    string
	ActiveItems   int
	DraftVersion  int
}

// ListProcessTemplateCategories returns every requirement category with its
// active and draft template versions.
func ListProcessTemplateCategories(ctx context.Context) ([]*ProcessTemplateCategoryRow, error) {
	types, err := odm_model.ListRequirementTypes(ctx)
	if err != nil {
		return nil, err
	}
	rows := make([]*ProcessTemplateCategoryRow, 0, len(types))
	for _, typ := range types {
		row := &ProcessTemplateCategoryRow{Category: typ}
		versions, err := odm_model.ListRequirementProcessTemplates(ctx, typ.ID)
		if err != nil {
			return nil, err
		}
		for _, item := range versions {
			if !item.IsPublished() {
				row.DraftVersion = item.Version
				continue
			}
			if item.Enabled && row.ActiveVersion == 0 {
				row.ActiveVersion, row.ActiveName = item.Version, item.Name
				if cfg, err := ParseProcessTemplateConfig(item.ConfigJSON); err == nil {
					row.ActiveItems = len(cfg.Items)
				}
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// ProcessConditionText describes a condition, e.g. "包材规格 有值".
func ProcessConditionText(cond *ProcessCondition) string {
	if cond == nil {
		return ""
	}
	label := cond.Label
	if label == "" {
		label = cond.Key
	}
	text := label + " " + ProcessOperatorLabel(cond.Operator)
	if cond.Operator != OperatorIsEmpty && cond.Operator != OperatorIsNotEmpty {
		text += " " + processValueText(cond.Value)
	}
	return text
}

// ProcessOperatorLabel returns the Chinese label of an operator.
func ProcessOperatorLabel(operator string) string {
	switch operator {
	case OperatorEq:
		return "等于"
	case OperatorNeq:
		return "不等于"
	case OperatorGt:
		return "大于"
	case OperatorGte:
		return "大于等于"
	case OperatorLt:
		return "小于"
	case OperatorLte:
		return "小于等于"
	case OperatorContains:
		return "包含"
	case OperatorNotContains:
		return "不包含"
	case OperatorIsEmpty:
		return "为空"
	case OperatorIsNotEmpty:
		return "有值"
	}
	return operator
}

func processValueText(value any) string {
	if list, err := schemaStringList(value); err == nil && list != nil {
		return strings.Join(list, "、")
	}
	if isEmptySchemaValue(value) {
		return "空"
	}
	return schemaDisplayString(value)
}
