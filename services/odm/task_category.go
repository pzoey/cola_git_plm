// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"

	odm_model "gitea.dev/models/odm"
)

// T04: a task uses a T02 task category (odm_task_type) and the extension
// fields of that category's schema. The category is chosen once at creation
// and locked afterwards; the task keeps the schema version it was saved with.
// The rules are the same as for requirements (T03): a category without an
// active schema stores version 0, an active version that cannot be loaded is
// an error, and old tasks are read and edited with their own version.

// TaskExtPrefix is the form-name prefix of one task category's fields.
func TaskExtPrefix(categoryID int64) string { return RequirementExtPrefix(categoryID) }

// ListEnabledTaskTypes returns the categories a new task may use.
func ListEnabledTaskTypes(ctx context.Context) ([]*odm_model.TaskType, error) {
	items, err := odm_model.ListTaskTypes(ctx)
	if err != nil {
		return nil, fmt.Errorf("读取任务分类失败: %w", err)
	}
	enabled := make([]*odm_model.TaskType, 0, len(items))
	for _, item := range items {
		if item.Enabled {
			enabled = append(enabled, item)
		}
	}
	return enabled, nil
}

// resolveNewTaskCategory picks the category of a new task by ID, falling back
// to the legacy type code. Only enabled categories may be used.
func resolveNewTaskCategory(ctx context.Context, typeID int64, code string) (*odm_model.TaskType, error) {
	var item *odm_model.TaskType
	if typeID > 0 {
		found, err := odm_model.GetTaskTypeByID(ctx, typeID)
		if err != nil {
			return nil, fmt.Errorf("请选择有效的任务分类")
		}
		item = found
	} else {
		code = strings.TrimSpace(code)
		if code == "" {
			return nil, fmt.Errorf("请选择任务分类")
		}
		found, err := odm_model.GetTaskTypeByCode(ctx, code)
		if err != nil {
			return nil, fmt.Errorf("读取任务分类失败: %w", err)
		}
		if found == nil {
			return nil, fmt.Errorf("任务分类不存在，请选择后台启用的分类")
		}
		item = found
	}
	if !item.Enabled {
		return nil, fmt.Errorf("任务分类「%s」已停用，请选择后台启用的分类", item.Name)
	}
	return item, nil
}

// activeTaskSchema returns the schema new tasks of the category use, or nil
// and version 0 when no schema is active. A configured version that cannot be
// loaded is returned as an error.
func activeTaskSchema(ctx context.Context, categoryID int64) (*SchemaDocument, int, error) {
	doc, version, err := LoadActiveSchema(ctx, odm_model.SchemaObjectTask, categoryID)
	if errors.Is(err, ErrSchemaNotActive) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, fieldConfigError(fmt.Errorf("读取任务分类 Schema 失败：%w", err))
	}
	return doc, version, nil
}

// TaskSchemaDocument returns the schema version stored on the task, or nil
// for version 0.
func TaskSchemaDocument(ctx context.Context, task *odm_model.ProjectTask) (*SchemaDocument, error) {
	if task == nil || task.SchemaVersion <= 0 {
		return nil, nil
	}
	if task.TaskTypeID <= 0 {
		return nil, fieldConfigError(errors.New("task category missing"))
	}
	doc, _, err := LoadSchemaDocument(ctx, odm_model.SchemaObjectTask, task.TaskTypeID, task.SchemaVersion)
	if err != nil {
		return nil, err
	}
	return doc, nil
}

// buildTaskExt validates the posted extension fields of the category on the
// server and returns the JSON to store. Without a schema no extension value
// may be posted.
func buildTaskExt(ctx context.Context, fill *SchemaFillContext, doc *SchemaDocument, categoryID int64, form url.Values, deferRequired bool) (string, error) {
	prefix := TaskExtPrefix(categoryID)
	for name := range form {
		if strings.HasPrefix(name, SchemaFormPrefix) && !strings.HasPrefix(name, prefix) {
			return "", fmt.Errorf("提交的内容与当前任务分类不符，请刷新页面后重试")
		}
	}
	if doc == nil {
		for name, items := range form {
			if strings.HasPrefix(name, prefix) && strings.TrimSpace(strings.Join(items, "")) != "" {
				return "", fieldConfigError(errors.New("task category schema version has no fields"))
			}
		}
		return "", nil
	}
	if unknown := doc.UnknownFormKeys(form, prefix); len(unknown) > 0 {
		sort.Strings(unknown)
		return "", fmt.Errorf("字段 %s 不属于当前任务分类，请刷新页面后重试", strings.Join(unknown, "、"))
	}
	values := map[string]any{}
	if form != nil {
		values = doc.ReadForm(form, prefix)
	}
	if fill != nil {
		if err := ApplySchemaDefaults(ctx, fill, doc, values); err != nil {
			return "", err
		}
	}
	normalized, err := doc.ValidateDataForCreate(values, deferRequired)
	if err != nil {
		return "", err
	}
	return encodeExtJSON(normalized)
}

func taskFormFields(doc *SchemaDocument, categoryID int64, values map[string]any, errs FieldErrors) []*SchemaFormField {
	fields := doc.FormFields(TaskExtPrefix(categoryID), values, errs)
	for _, field := range fields {
		field.ID = fmt.Sprintf("odm-task-ext-%d-%s", categoryID, strings.ReplaceAll(field.Key, "_", "-"))
	}
	return fields
}

// TaskExtFormsForNew returns one block per enabled category with an active
// schema (or a configured version that cannot be loaded).
func TaskExtFormsForNew(ctx context.Context, types []*odm_model.TaskType, selectedID int64, posted url.Values, errs FieldErrors) []*RequirementExtFormSection {
	sections := make([]*RequirementExtFormSection, 0)
	for _, typ := range types {
		if typ.ID <= 0 || !typ.Enabled || typ.ActiveSchemaVersion <= 0 {
			continue
		}
		doc, version, err := activeTaskSchema(ctx, typ.ID)
		if err != nil {
			sections = append(sections, &RequirementExtFormSection{
				CategoryID: typ.ID, CategoryName: typ.Name, SchemaVersion: typ.ActiveSchemaVersion, LoadError: err.Error(),
			})
			continue
		}
		if doc == nil {
			continue
		}
		values, fieldErrs := map[string]any{}, FieldErrors(nil)
		if typ.ID == selectedID {
			if posted != nil {
				values = doc.ReadForm(posted, TaskExtPrefix(typ.ID))
			}
			fieldErrs = errs
		}
		if posted == nil {
			for key, value := range PreviewSchemaDefaults(ctx, nil, doc) {
				if _, exists := values[key]; !exists {
					values[key] = value
				}
			}
		}
		sections = append(sections, &RequirementExtFormSection{
			CategoryID: typ.ID, CategoryName: typ.Name, SchemaVersion: version,
			Fields: taskFormFields(doc, typ.ID, values, fieldErrs),
		})
	}
	return sections
}

// TaskExtFormForEdit returns the block of the version stored on the task.
// A version that cannot be read is returned as a block with LoadError.
func TaskExtFormForEdit(ctx context.Context, task *odm_model.ProjectTask, categoryName string, posted url.Values, errs FieldErrors) *RequirementExtFormSection {
	if task == nil || task.SchemaVersion <= 0 {
		return nil
	}
	section := &RequirementExtFormSection{CategoryID: task.TaskTypeID, CategoryName: categoryName, SchemaVersion: task.SchemaVersion}
	doc, err := TaskSchemaDocument(ctx, task)
	if err != nil {
		section.LoadError = err.Error()
		return section
	}
	values := decodeRequirementExt(task.ExtJSON)
	if posted != nil {
		values = doc.ReadForm(posted, TaskExtPrefix(task.TaskTypeID))
	}
	section.Fields = taskFormFields(doc, task.TaskTypeID, values, errs)
	return section
}

// TaskExtForDisplay renders the stored values with the task's own version.
func TaskExtForDisplay(ctx context.Context, task *odm_model.ProjectTask) *RequirementExtView {
	view := &RequirementExtView{SchemaVersion: task.SchemaVersion}
	if task.SchemaVersion <= 0 {
		return view
	}
	doc, err := TaskSchemaDocument(ctx, task)
	if err != nil {
		view.Error = err.Error()
		return view
	}
	values := decodeRequirementExt(task.ExtJSON)
	for _, field := range doc.Fields {
		view.Fields = append(view.Fields, &RequirementExtValue{Label: field.Label, Value: requirementExtDisplayValue(field, values[field.Key])})
	}
	return view
}

// TaskCategoryName returns the category name of a task for display.
func TaskCategoryName(ctx context.Context, task *odm_model.ProjectTask) string {
	if task == nil {
		return ""
	}
	if task.TaskTypeID > 0 {
		if item, err := odm_model.GetTaskTypeByID(ctx, task.TaskTypeID); err == nil {
			return item.Name
		}
	}
	return projectTaskTypeLabel(task.TaskType)
}
