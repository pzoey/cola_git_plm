// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
)

const schemaDictionaryKeyword = "x-dictionary"

// resolveSchemaDictionaryOptions builds the snapshot saved with a published
// schema. A draft cloned from an earlier version gets the current choices.
func resolveSchemaDictionaryOptions(ctx context.Context, raw string) (string, error) {
	if len(raw) > schemaMaxBytes {
		return "", fmt.Errorf("Schema 不能超过 %d 字节", schemaMaxBytes)
	}
	var document map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &document); err != nil {
		return raw, nil // The schema parser reports malformed documents.
	}
	var properties map[string]json.RawMessage
	if err := json.Unmarshal(document["properties"], &properties); err != nil {
		return raw, nil
	}
	type binding struct {
		key      string
		code     string
		control  string
		property map[string]json.RawMessage
	}
	var bindings []binding
	var codes []string
	for _, key := range sortedRawKeys(properties) {
		var property map[string]json.RawMessage
		if err := json.Unmarshal(properties[key], &property); err != nil {
			continue
		}
		value, ok := property[schemaDictionaryKeyword]
		if !ok {
			continue
		}
		entry := binding{key: key, property: property}
		if err := json.Unmarshal(value, &entry.code); err != nil || !dictionaryCodePattern.MatchString(entry.code) {
			return "", fmt.Errorf("字段 %s 的字典编码无效", key)
		}
		if err := json.Unmarshal(property["x-control"], &entry.control); err != nil ||
			(entry.control != SchemaControlSelect && entry.control != SchemaControlMultiSelect) {
			return "", fmt.Errorf("字段 %s 只可为单选或多选控件绑定字典", key)
		}
		bindings = append(bindings, entry)
		codes = append(codes, entry.code)
	}
	if len(bindings) == 0 {
		return raw, nil
	}
	choices, err := loadDictionaryChoices(ctx, codes)
	if err != nil {
		return "", err
	}
	for _, entry := range bindings {
		options := choices[entry.code].options(true)
		if len(options) == 0 {
			return "", fmt.Errorf("字段 %s 引用的字典 %s 不存在、已停用或没有启用选项", entry.key, entry.code)
		}
		values, labels := make([]string, 0, len(options)), make([]string, 0, len(options))
		for _, option := range options {
			values = append(values, option.Value)
			labels = append(labels, option.Label)
		}
		enum, _ := json.Marshal(values)
		entry.property["x-enum-labels"], _ = json.Marshal(labels)
		switch entry.control {
		case SchemaControlSelect:
			entry.property["enum"] = enum
		case SchemaControlMultiSelect:
			items := map[string]json.RawMessage{}
			if existing, ok := entry.property["items"]; ok {
				if err := json.Unmarshal(existing, &items); err != nil || items == nil {
					return "", fmt.Errorf("字段 %s 的 items 必须是对象", entry.key)
				}
			} else {
				items["type"] = json.RawMessage(`"string"`)
			}
			items["enum"] = enum
			entry.property["items"], _ = json.Marshal(items)
		}
		properties[entry.key], _ = json.Marshal(entry.property)
	}
	document["properties"], _ = json.Marshal(properties)
	resolved, _ := json.Marshal(document)
	return string(resolved), nil
}
