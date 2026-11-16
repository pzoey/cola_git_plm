// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

// WizardAttributeOption contains the selection state for one attribute option.
type WizardAttributeOption struct {
	Value    string
	Label    string
	Selected bool
}

// WizardAttribute is shared by the creation and evolution forms.
type WizardAttribute struct {
	ID       int64
	Name     string
	Unit     string
	DataType string
	Required bool
	Editable bool
	Value    string
	Options  []WizardAttributeOption
}

// attributeInput converts stored typed JSON into the existing form input format.
func attributeInput(raw string) string {
	var value any
	if json.Unmarshal([]byte(raw), &value) != nil {
		return raw
	}
	var items []string
	switch value := value.(type) {
	case string:
		items = []string{value}
	case bool:
		items = []string{strconv.FormatBool(value)}
	case float64:
		items = []string{strconv.FormatFloat(value, 'f', -1, 64)}
	case []any:
		for _, item := range value {
			text, ok := item.(string)
			if !ok {
				return ""
			}
			items = append(items, text)
		}
	default:
		return ""
	}
	encoded, _ := json.Marshal(items)
	return string(encoded)
}

// ListVersionAttributeValues reads saved values only, never workspace data.
func ListVersionAttributeValues(ctx context.Context, versionID int64) ([]*odm_model.AttributeValue, error) {
	values := make([]*odm_model.AttributeValue, 0)
	if versionID <= 0 {
		return values, nil
	}
	err := db.GetEngine(ctx).Where("product_version_id = ?", versionID).Asc("id").Find(&values)
	return values, err
}

// scopedWizardAttributes applies the current configuration to inherited values.
// Incompatible historical values fall back to the current default.
func scopedWizardAttributes(ctx context.Context, categoryID int64, scope string, inherited []*odm_model.AttributeValue, submitted map[int64]string, validate bool) ([]WizardAttribute, []*odm_model.AttributeValue, error) {
	configs, err := odm_model.ListCategoryAttributes(ctx, categoryID)
	if err != nil {
		return nil, nil, err
	}
	old := make(map[int64]string, len(inherited))
	for _, value := range inherited {
		old[value.AttributeID] = attributeInput(value.ValueJSON)
	}
	allowed := make(map[int64]bool)
	fields := make([]WizardAttribute, 0)
	values := make([]*odm_model.AttributeValue, 0)
	for _, config := range configs {
		if config.ValueScope != scope {
			continue
		}
		attribute, err := odm_model.GetAttributeByID(ctx, config.AttributeID)
		if err != nil {
			return nil, nil, err
		}
		if attribute.Status != "enabled" {
			continue
		}
		allowed[attribute.ID] = config.Visible && config.Editable
		raw := attributeInput(attribute.DefaultValue)
		if previous, ok := old[attribute.ID]; ok {
			if _, empty, err := normalizeProductAttribute(attribute, previous); err == nil && !empty {
				raw = previous
			}
		}
		if input, ok := submitted[attribute.ID]; ok && allowed[attribute.ID] {
			raw = input
		}
		typed, empty, valueErr := normalizeProductAttribute(attribute, raw)
		if validate {
			if valueErr != nil {
				return nil, nil, fmt.Errorf("属性 [%s]：%w", attribute.AttributeName, valueErr)
			}
			if empty && config.Required {
				return nil, nil, fmt.Errorf("属性 [%s] 为必填项", attribute.AttributeName)
			}
			if !empty {
				encoded, err := json.Marshal(typed)
				if err != nil {
					return nil, nil, err
				}
				values = append(values, &odm_model.AttributeValue{AttributeID: attribute.ID, ValueJSON: string(encoded)})
			}
		}
		if !config.Visible {
			continue
		}
		var selected []string
		if err := json.Unmarshal([]byte(raw), &selected); err != nil {
			selected = []string{raw}
		}
		field := WizardAttribute{
			ID: attribute.ID, Name: attribute.AttributeName, Unit: attribute.Unit,
			DataType: attribute.DataType, Required: config.Required, Editable: config.Editable,
		}
		if len(selected) > 0 {
			field.Value = selected[0]
		}
		var options []AttributeOption
		if attribute.OptionsJSON != "" {
			if err := json.Unmarshal([]byte(attribute.OptionsJSON), &options); err != nil {
				return nil, nil, fmt.Errorf("属性 [%s] 的选项配置无效: %w", attribute.AttributeName, err)
			}
		}
		for _, option := range options {
			chosen := false
			for _, value := range selected {
				chosen = chosen || value == option.Value
			}
			field.Options = append(field.Options, WizardAttributeOption{Value: option.Value, Label: option.Label, Selected: chosen})
		}
		fields = append(fields, field)
	}
	if validate {
		for id := range submitted {
			if !allowed[id] {
				return nil, nil, fmt.Errorf("提交了未配置或不可编辑的属性，ID: %d", id)
			}
		}
	}
	return fields, values, nil
}

// ProductWizardAttributes prepares product or version fields for a wizard form.
func ProductWizardAttributes(ctx context.Context, categoryID int64, scope string, inherited []*odm_model.AttributeValue, submitted map[int64]string) ([]WizardAttribute, error) {
	fields, _, err := scopedWizardAttributes(ctx, categoryID, scope, inherited, submitted, false)
	return fields, err
}

func buildWizardAttributeValues(ctx context.Context, categoryID int64, scope string, inherited []*odm_model.AttributeValue, submitted map[int64]string) ([]*odm_model.AttributeValue, error) {
	_, values, err := scopedWizardAttributes(ctx, categoryID, scope, inherited, submitted, true)
	return values, err
}
