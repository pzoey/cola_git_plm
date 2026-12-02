// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// SchemaFormPrefix is the default form-name prefix of extension fields, so
// they never clash with the object's common form fields.
const SchemaFormPrefix = "ext."

// SchemaFormOption is one rendered option.
type SchemaFormOption struct {
	Value    string
	Label    string
	Selected bool
}

// SchemaFormField is the view model of one extension field for the shared
// template odm/schema/form_fields.
type SchemaFormField struct {
	Key          string
	Name         string
	ID           string
	Label        string
	Description  string
	Placeholder  string
	Control      string
	ControlLabel string
	Unit         string // number fields only
	Required     bool
	Value        string
	Options      []SchemaFormOption
	Min          string
	Max          string
	Step         string
	MaxLength    int
	Error        string
}

// FormFields builds the view models from current values (as returned by
// ValidateData or decoded ext_json) and optional field errors.
func (d *SchemaDocument) FormFields(prefix string, values map[string]any, errs FieldErrors) []*SchemaFormField {
	if d == nil {
		return nil
	}
	if prefix == "" {
		prefix = SchemaFormPrefix
	}
	fields := make([]*SchemaFormField, 0, len(d.Fields))
	for _, field := range d.Fields {
		view := &SchemaFormField{
			Key: field.Key, Name: prefix + field.Key, ID: "odm-ext-" + strings.ReplaceAll(field.Key, "_", "-"),
			Label: field.Label, Description: field.Description, Placeholder: field.Placeholder,
			Control: field.Control, ControlLabel: SchemaControlLabel(field.Control), Required: field.Required,
			Error: errs[field.Key],
		}
		value := values[field.Key]
		switch field.Control {
		case SchemaControlText, SchemaControlTextarea:
			view.Value = schemaDisplayString(value)
			view.MaxLength = schemaDefaultTextMax
			if field.Control == SchemaControlTextarea {
				view.MaxLength = schemaDefaultAreaMax
			}
			if field.MaxLength != nil {
				view.MaxLength = *field.MaxLength
			}
		case SchemaControlURL:
			view.Value = schemaDisplayString(value)
			view.MaxLength = schemaDefaultURLMax
			if field.MaxLength != nil {
				view.MaxLength = *field.MaxLength
			}
		case SchemaControlNumber:
			view.Value = schemaDisplayString(value)
			view.Unit = field.Unit
			view.Step = "any"
			if field.Integer {
				view.Step = "1"
			}
			if field.Minimum != nil {
				view.Min = formatSchemaFloat(*field.Minimum)
			}
			if field.Maximum != nil {
				view.Max = formatSchemaFloat(*field.Maximum)
			}
		case SchemaControlDate:
			view.Value = schemaDisplayString(value)
		case SchemaControlDatetime:
			// datetime-local inputs take the local wall time without zone.
			text := schemaDisplayString(value)
			if parsed, err := time.Parse(time.RFC3339, text); err == nil {
				text = parsed.In(time.Local).Format(schemaDatetimeLayout)
			}
			view.Value = text
		case SchemaControlBoolean:
			view.Value = schemaDisplayString(value)
			view.Options = []SchemaFormOption{
				{Value: "true", Label: "是", Selected: view.Value == "true"},
				{Value: "false", Label: "否", Selected: view.Value == "false"},
			}
		case SchemaControlSelect:
			view.Value = schemaDisplayString(value)
			for _, option := range field.Options {
				view.Options = append(view.Options, SchemaFormOption{Value: option.Value, Label: option.Label, Selected: option.Value == view.Value})
			}
		case SchemaControlMultiSelect:
			picked := map[string]bool{}
			if list, err := schemaStringList(value); err == nil {
				for _, item := range list {
					picked[item] = true
				}
			}
			for _, option := range field.Options {
				view.Options = append(view.Options, SchemaFormOption{Value: option.Value, Label: option.Label, Selected: picked[option.Value]})
			}
		}
		fields = append(fields, view)
	}
	return fields
}

func schemaDisplayString(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return formatSchemaFloat(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case int:
		return strconv.Itoa(v)
	case fmt.Stringer:
		return v.String()
	}
	return fmt.Sprint(value)
}

// ReadForm collects the raw extension values posted by the shared form
// template. The result is meant for ValidateData; keys outside the schema are
// not read, so a forged field never reaches the stored data.
func (d *SchemaDocument) ReadForm(form url.Values, prefix string) map[string]any {
	if prefix == "" {
		prefix = SchemaFormPrefix
	}
	values := map[string]any{}
	if d == nil {
		return values
	}
	for _, field := range d.Fields {
		name := prefix + field.Key
		if field.Control == SchemaControlMultiSelect {
			if items := form[name]; len(items) > 0 {
				values[field.Key] = append([]string(nil), items...)
			}
			continue
		}
		if value := form.Get(name); value != "" {
			values[field.Key] = value
		}
	}
	return values
}

// UnknownFormKeys returns posted names with the prefix that are not fields of
// the schema; callers may reject such a request instead of silently ignoring it.
func (d *SchemaDocument) UnknownFormKeys(form url.Values, prefix string) []string {
	if prefix == "" {
		prefix = SchemaFormPrefix
	}
	unknown := make([]string, 0)
	for name := range form {
		if key, ok := strings.CutPrefix(name, prefix); ok && d.Field(key) == nil {
			unknown = append(unknown, key)
		}
	}
	return unknown
}
