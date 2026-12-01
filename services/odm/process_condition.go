// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	odm_model "gitea.dev/models/odm"
)

// Start conditions are evaluated on the server whenever release eligibility
// is needed: on the requirement detail page, on the task detail page and in
// ReleaseProjectTask. Nothing is cached, so an edit of the requirement is
// reflected at once for every task that has not started; started, completed
// and cancelled tasks are never re-evaluated or changed (SDD §26.4).
//
// Fields are read from the requirement with the schema version it was saved
// with. A missing schema, a field missing from that version, a changed field
// type or extension data that fails validation never counts as satisfied
// (SDD §26.3).

// ProcessConditionResult is the evaluation of one start condition.
type ProcessConditionResult struct {
	Condition string
	Current   string
	Met       bool
	// Problem explains a condition that cannot be evaluated; it is unmet.
	Problem string
}

// Text describes the condition for the user, with the current value.
func (r *ProcessConditionResult) Text() string {
	if r.Problem != "" {
		return r.Condition + "（" + r.Problem + "）"
	}
	return r.Condition + "（当前：" + r.Current + "）"
}

// ProcessStartCheck is the release eligibility of one task.
type ProcessStartCheck struct {
	HasConditions bool
	Ready         bool
	Results       []*ProcessConditionResult
}

// Unmet returns the unmet conditions.
func (c *ProcessStartCheck) Unmet() []*ProcessConditionResult {
	if c == nil {
		return nil
	}
	unmet := make([]*ProcessConditionResult, 0)
	for _, result := range c.Results {
		if !result.Met {
			unmet = append(unmet, result)
		}
	}
	return unmet
}

// UnmetText lists the unmet conditions in one line.
func (c *ProcessStartCheck) UnmetText() string {
	parts := make([]string, 0)
	for _, result := range c.Unmet() {
		parts = append(parts, result.Text())
	}
	return strings.Join(parts, "；")
}

// processRequirementValues reads the fields a condition may reference.
type processRequirementValues struct {
	requirement *odm_model.ProjectRequirement
	common      map[string]*FieldCatalogEntry
	doc         *SchemaDocument
	ext         map[string]any
	extProblem  string
}

func loadProcessRequirementValues(ctx context.Context, requirement *odm_model.ProjectRequirement, needExt bool) *processRequirementValues {
	values := &processRequirementValues{requirement: requirement, common: map[string]*FieldCatalogEntry{}}
	for _, field := range commonFieldsFor(odm_model.SchemaObjectRequirement) {
		values.common[field.Key] = field
	}
	if !needExt {
		return values
	}
	if requirement.SchemaVersion <= 0 {
		values.extProblem = "需求没有分类扩展字段（Schema 版本 0）"
		return values
	}
	doc, err := RequirementSchemaDocument(ctx, requirement)
	if err != nil || doc == nil {
		values.extProblem = fmt.Sprintf("需求的分类 Schema v%d 无法读取，请联系管理员", requirement.SchemaVersion)
		return values
	}
	_, ext, err := doc.ValidateJSON(requirement.ExtJSON)
	if err != nil {
		values.extProblem = "需求扩展数据未通过校验：" + err.Error()
		return values
	}
	values.doc, values.ext = doc, ext
	return values
}

// requirementCommonValue returns the current value of a common field in the
// same normalized form as extension values.
func requirementCommonValue(item *odm_model.ProjectRequirement, key string) any {
	switch key {
	case "title":
		return strings.TrimSpace(item.Title)
	case "status":
		return item.Status
	case "source_type":
		return item.SourceType
	case "priority":
		return item.Priority
	case "expected_completion_at":
		if item.ExpectedCompletionAt.IsZero() {
			return nil
		}
		return item.ExpectedCompletionDate()
	case "expected_result":
		return strings.TrimSpace(item.ExpectedResult)
	case "acceptance_criteria":
		return strings.TrimSpace(item.AcceptanceCriteria)
	case "created_at":
		if item.CreatedAt.IsZero() {
			return nil
		}
		return item.CreatedAt.Format(time.RFC3339)
	}
	return nil
}

// EvaluateProcessConditions evaluates start conditions against a requirement.
func EvaluateProcessConditions(ctx context.Context, conditions []*ProcessCondition, requirement *odm_model.ProjectRequirement) *ProcessStartCheck {
	check := &ProcessStartCheck{HasConditions: len(conditions) > 0, Ready: true}
	if len(conditions) == 0 {
		return check
	}
	needExt := false
	for _, cond := range conditions {
		needExt = needExt || cond.Source == FieldSourceExtension || cond.Source == FieldSourceComputed
	}
	values := loadProcessRequirementValues(ctx, requirement, needExt)
	for _, cond := range conditions {
		result := evaluateProcessCondition(cond, values)
		check.Results = append(check.Results, result)
		check.Ready = check.Ready && result.Met
	}
	return check
}

func evaluateProcessCondition(cond *ProcessCondition, values *processRequirementValues) *ProcessConditionResult {
	result := &ProcessConditionResult{Condition: ProcessConditionText(cond)}
	var value any
	var options []SchemaOption
	switch cond.Source {
	case FieldSourceCommon:
		entry := values.common[cond.Key]
		if entry == nil {
			result.Problem = "该公共字段已不可用，请联系管理员"
			return result
		}
		if entry.Type != cond.FieldType {
			result.Problem = "字段类型已变化，请联系管理员"
			return result
		}
		value, options = requirementCommonValue(values.requirement, cond.Key), entry.Options
	case FieldSourceExtension:
		if values.extProblem != "" {
			result.Problem = values.extProblem
			return result
		}
		field := values.doc.Field(cond.Key)
		if field == nil {
			result.Problem = fmt.Sprintf("字段不在需求的 Schema v%d 中，请联系管理员", values.requirement.SchemaVersion)
			return result
		}
		if field.Control != cond.FieldType {
			result.Problem = "字段类型已变化，请联系管理员"
			return result
		}
		value, options = values.ext[cond.Key], field.Options
	case FieldSourceComputed:
		return evaluateComputedProcessCondition(cond, values, result)
	default:
		result.Problem = "字段来源未知，请联系管理员"
		return result
	}
	result.Current = processDisplayValue(value, options)
	met, err := compareProcessValue(cond.FieldType, cond.Operator, value, cond.Value)
	if err != nil {
		result.Problem = err.Error()
		return result
	}
	result.Met = met
	return result
}

// evaluateComputedProcessCondition evaluates the read-only purchase check
// judgement (V2.18). Its value is a boolean derived from the requirement's
// extension data: empty when needs_purchase_check is not filled (尚未评估),
// true when it is false (不必需) or when it is true and purchase_status is
// done, false otherwise. Missing fields, changed types or invalid data are
// problems and never satisfied.
func evaluateComputedProcessCondition(cond *ProcessCondition, values *processRequirementValues, result *ProcessConditionResult) *ProcessConditionResult {
	if cond.Key != ProcessComputedPurchaseCheck {
		result.Problem = "只读判定不可用，请联系管理员"
		return result
	}
	if cond.FieldType != SchemaControlBoolean {
		result.Problem = "字段类型已变化，请联系管理员"
		return result
	}
	if values.extProblem != "" {
		result.Problem = values.extProblem
		return result
	}
	needField := values.doc.Field(processPurchaseCheckNeedKey)
	statusField := values.doc.Field(processPurchaseCheckStatusKey)
	if needField == nil || statusField == nil {
		result.Problem = fmt.Sprintf("需求的 Schema v%d 缺少是否需要采购核查或采购核查字段，请联系管理员", values.requirement.SchemaVersion)
		return result
	}
	if needField.Control != SchemaControlBoolean || statusField.Control != SchemaControlSelect {
		result.Problem = "字段类型已变化，请联系管理员"
		return result
	}
	var value any
	switch need := values.ext[processPurchaseCheckNeedKey].(type) {
	case nil:
		result.Current = "尚未评估"
	case bool:
		if !need {
			result.Current = "不必需"
			value = true
		} else {
			status := values.ext[processPurchaseCheckStatusKey]
			result.Current = processDisplayValue(status, statusField.Options)
			text, _ := status.(string)
			value = strings.TrimSpace(text) == processPurchaseCheckStatusDone
		}
	default:
		result.Problem = "是否需要采购核查的取值不是布尔值，请联系管理员"
		return result
	}
	met, err := compareProcessValue(SchemaControlBoolean, cond.Operator, value, cond.Value)
	if err != nil {
		result.Problem = err.Error()
		return result
	}
	result.Met = met
	return result
}

func processDisplayValue(value any, options []SchemaOption) string {
	if isEmptySchemaValue(value) {
		return "空"
	}
	labelOf := func(v string) string {
		for _, option := range options {
			if option.Value == v {
				return option.Label
			}
		}
		return v
	}
	if list, err := schemaStringList(value); err == nil {
		labels := make([]string, 0, len(list))
		for _, item := range list {
			labels = append(labels, labelOf(item))
		}
		return strings.Join(labels, "、")
	}
	if text, ok := value.(string); ok {
		return labelOf(text)
	}
	if flag, ok := value.(bool); ok {
		if flag {
			return "是"
		}
		return "否"
	}
	return schemaDisplayString(value)
}

// compareProcessValue applies one whitelisted operator. Empty values satisfy
// is_empty, neq and not_contains only.
func compareProcessValue(fieldType, operator string, current, expected any) (bool, error) {
	empty := isEmptySchemaValue(current)
	switch operator {
	case OperatorIsEmpty:
		return empty, nil
	case OperatorIsNotEmpty:
		return !empty, nil
	}
	switch fieldType {
	case SchemaControlText, SchemaControlTextarea, SchemaControlSelect:
		left, right := schemaDisplayString(current), strings.TrimSpace(schemaDisplayString(expected))
		switch operator {
		case OperatorEq:
			return !empty && strings.TrimSpace(left) == right, nil
		case OperatorNeq:
			return empty || strings.TrimSpace(left) != right, nil
		}
	case SchemaControlNumber:
		right, err := schemaNumber(expected)
		if err != nil {
			return false, fmt.Errorf("比较值不是数字，请联系管理员")
		}
		if empty {
			return operator == OperatorNeq, nil
		}
		left, err := schemaNumber(current)
		if err != nil {
			return false, fmt.Errorf("当前值不是数字")
		}
		return compareOrdered(operator, compareFloat(left, right))
	case SchemaControlBoolean:
		right, ok := expected.(bool)
		if !ok {
			return false, fmt.Errorf("比较值不是布尔值，请联系管理员")
		}
		left, ok := current.(bool)
		if operator == OperatorEq {
			return ok && left == right, nil
		}
	case SchemaControlDate, SchemaControlDatetime:
		right, err := parseProcessTime(fieldType, expected)
		if err != nil {
			return false, fmt.Errorf("比较值不是有效日期，请联系管理员")
		}
		if empty {
			return false, nil
		}
		left, err := parseProcessTime(fieldType, current)
		if err != nil {
			return false, fmt.Errorf("当前值不是有效日期")
		}
		return compareOrdered(operator, left.Compare(right))
	case SchemaControlMultiSelect:
		right := strings.TrimSpace(schemaDisplayString(expected))
		list, _ := schemaStringList(current)
		has := false
		for _, item := range list {
			has = has || item == right
		}
		switch operator {
		case OperatorContains:
			return has, nil
		case OperatorNotContains:
			return !has, nil
		}
	}
	return false, fmt.Errorf("操作符 %s 不适用于该字段类型，请联系管理员", operator)
}

func compareFloat(left, right float64) int {
	switch {
	case left < right:
		return -1
	case left > right:
		return 1
	}
	return 0
}

func compareOrdered(operator string, cmp int) (bool, error) {
	switch operator {
	case OperatorEq:
		return cmp == 0, nil
	case OperatorNeq:
		return cmp != 0, nil
	case OperatorGt:
		return cmp > 0, nil
	case OperatorGte:
		return cmp >= 0, nil
	case OperatorLt:
		return cmp < 0, nil
	case OperatorLte:
		return cmp <= 0, nil
	}
	return false, fmt.Errorf("操作符 %s 不适用于该字段类型，请联系管理员", operator)
}

func parseProcessTime(fieldType string, value any) (time.Time, error) {
	text, ok := value.(string)
	if !ok {
		return time.Time{}, fmt.Errorf("not a date")
	}
	text = strings.TrimSpace(text)
	if fieldType == SchemaControlDate {
		return time.Parse("2006-01-02", text)
	}
	return parseSchemaDatetime(text)
}

// EvaluateTaskStartConditions returns the release eligibility of a task from
// its configuration snapshot. A task without a snapshot or without
// conditions is ready.
func EvaluateTaskStartConditions(ctx context.Context, task *odm_model.ProjectTask, requirement *odm_model.ProjectRequirement) (*ProcessStartCheck, error) {
	cfg, err := ParseProcessTaskConfig(task.ProcessConfigJSON)
	if err != nil {
		return nil, err
	}
	if cfg == nil || len(cfg.StartConditions) == 0 {
		return &ProcessStartCheck{Ready: true}, nil
	}
	if requirement == nil {
		return nil, fmt.Errorf("任务所属工作事项不存在")
	}
	return EvaluateProcessConditions(ctx, cfg.StartConditions, requirement), nil
}
