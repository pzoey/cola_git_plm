// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The category schema is a controlled subset of JSON Schema (draft 2020-12
// keywords plus a few x- extensions). It is parsed and enforced by this file
// instead of a general JSON Schema validator: the subset must reject every
// keyword outside the nine supported controls ($ref, patternProperties,
// conditionals, remote references, ...), must keep the property order for
// form rendering and must expose field metadata to the field catalog. A
// general validator would accept far more than the product allows, so it would
// still need this parser in front of it.

// Supported controls (PRD §24.2, SDD §24.4).
const (
	SchemaControlText        = "text"
	SchemaControlTextarea    = "textarea"
	SchemaControlNumber      = "number"
	SchemaControlDate        = "date"
	SchemaControlDatetime    = "datetime"
	SchemaControlBoolean     = "boolean"
	SchemaControlSelect      = "select"
	SchemaControlMultiSelect = "multi_select"
	// SchemaControlURL is an http(s) link, shown as a link on detail pages.
	SchemaControlURL = "url"
)

// SchemaControls lists the controls in display order.
var SchemaControls = []string{
	SchemaControlText, SchemaControlTextarea, SchemaControlNumber, SchemaControlDate,
	SchemaControlDatetime, SchemaControlBoolean, SchemaControlSelect, SchemaControlMultiSelect,
	SchemaControlURL,
}

// SchemaControlLabel returns the Chinese label of a control.
func SchemaControlLabel(control string) string {
	switch control {
	case SchemaControlText:
		return "单行文本"
	case SchemaControlTextarea:
		return "多行文本"
	case SchemaControlNumber:
		return "数字"
	case SchemaControlDate:
		return "日期"
	case SchemaControlDatetime:
		return "日期时间"
	case SchemaControlBoolean:
		return "是/否"
	case SchemaControlSelect:
		return "单选"
	case SchemaControlMultiSelect:
		return "多选"
	case SchemaControlURL:
		return "链接"
	default:
		return control
	}
}

const (
	schemaDialect              = "https://json-schema.org/draft/2020-12/schema"
	schemaMaxBytes             = 60000
	schemaMaxFields            = 100
	schemaMaxOptions           = 200
	schemaMaxDictionaryOptions = 1000
	schemaMaxLabelRunes        = 100
	schemaMaxDescRunes         = 500
	schemaMaxOptionRunes       = 100
	schemaDefaultTextMax       = 500
	schemaDefaultAreaMax       = 5000
	schemaHardTextMax          = 20000
	schemaDefaultURLMax        = 2000
	schemaMaxUnitRunes         = 20
	schemaDatetimeLayout       = "2006-01-02T15:04"
	schemaDatetimeLayoutS      = "2006-01-02T15:04:05"
)

var schemaKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// SchemaOption is one option of a select or multi_select field.
type SchemaOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// SchemaField is one extension field. Pointers are nil when unset.
type SchemaField struct {
	Key         string
	Label       string
	Description string
	Placeholder string
	Control     string
	// Unit is the optional unit of a number field (x-unit), shown beside the
	// input and after the value on detail pages.
	Unit      string
	Required  bool
	Integer   bool
	Options   []SchemaOption
	MinLength *int
	MaxLength *int
	Minimum   *float64
	Maximum   *float64
	MinItems  *int
	MaxItems  *int
	// AutoFill and the fill source are optional create-time defaults (SDD §26.8).
	AutoFill  bool
	FillType  string
	FillValue any
	FillPath  string
}

// HasOption reports whether value is one of the field's option values.
func (f *SchemaField) HasOption(value string) bool {
	for _, option := range f.Options {
		if option.Value == value {
			return true
		}
	}
	return false
}

// SchemaDocument is a parsed, validated category schema.
type SchemaDocument struct {
	Title       string
	Description string
	Fields      []*SchemaField
	byKey       map[string]*SchemaField
}

// Field returns the field with the key, or nil.
func (d *SchemaDocument) Field(key string) *SchemaField {
	if d == nil {
		return nil
	}
	return d.byKey[key]
}

// SchemaErrors collects every problem found in a schema document so the
// administrator sees all of them at once.
type SchemaErrors []string

func (e SchemaErrors) Error() string { return strings.Join(e, "；") }

// FieldErrors maps a field key to its validation message.
type FieldErrors map[string]string

func (e FieldErrors) Error() string {
	keys := make([]string, 0, len(e))
	for key := range e {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"："+e[key])
	}
	return "部分字段填写有误：" + strings.Join(parts, "；")
}

// EmptySchemaJSON is the baseline schema without extension fields.
const EmptySchemaJSON = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "additionalProperties": false,
  "required": [],
  "properties": {}
}`

// CanonicalSchemaJSON returns the indented form stored in the database and
// the SHA-256 of the compact form.
func CanonicalSchemaJSON(raw []byte) (string, string, error) {
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return "", "", fmt.Errorf("JSON 格式错误：%w", err)
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, compact.Bytes(), "", "  "); err != nil {
		return "", "", fmt.Errorf("JSON 格式错误：%w", err)
	}
	sum := sha256.Sum256(compact.Bytes())
	return pretty.String(), hex.EncodeToString(sum[:]), nil
}

// ParseSchemaDocument parses and validates a schema document. The returned
// error is SchemaErrors when the document is well-formed JSON but breaks a rule.
func ParseSchemaDocument(raw []byte) (*SchemaDocument, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, SchemaErrors{"Schema 不能为空"}
	}
	if len(raw) > schemaMaxBytes {
		return nil, SchemaErrors{fmt.Sprintf("Schema 不能超过 %d 字节", schemaMaxBytes)}
	}
	if !json.Valid(raw) {
		return nil, SchemaErrors{"Schema 不是合法的 JSON"}
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, SchemaErrors{"Schema 顶层必须是 JSON 对象"}
	}
	errs := SchemaErrors{}
	allowedTop := map[string]bool{"$schema": true, "type": true, "title": true, "description": true, "additionalProperties": true, "required": true, "properties": true}
	for _, key := range sortedRawKeys(top) {
		if !allowedTop[key] {
			errs = append(errs, fmt.Sprintf("不支持顶层关键字 %q", key))
		}
	}
	doc := &SchemaDocument{byKey: map[string]*SchemaField{}}
	if value, ok := top["$schema"]; ok {
		var dialect string
		if json.Unmarshal(value, &dialect) != nil || dialect != schemaDialect {
			errs = append(errs, "$schema 只能是 "+schemaDialect)
		}
	}
	var typ string
	if json.Unmarshal(top["type"], &typ) != nil || typ != "object" {
		errs = append(errs, `顶层 type 必须为 "object"`)
	}
	var additional bool
	if value, ok := top["additionalProperties"]; !ok || json.Unmarshal(value, &additional) != nil || additional {
		errs = append(errs, "顶层必须声明 additionalProperties: false，禁止未知字段")
	}
	if value, ok := top["title"]; ok {
		doc.Title = decodeSchemaText(value, "title", schemaMaxLabelRunes, &errs)
	}
	if value, ok := top["description"]; ok {
		doc.Description = decodeSchemaText(value, "description", schemaMaxDescRunes, &errs)
	}

	keys, props, err := orderedObject(top["properties"])
	if err != nil {
		errs = append(errs, "properties 必须是对象："+err.Error())
	}
	if len(keys) > schemaMaxFields {
		errs = append(errs, fmt.Sprintf("扩展字段不能超过 %d 个", schemaMaxFields))
	}
	for i, key := range keys {
		if !schemaKeyPattern.MatchString(key) {
			errs = append(errs, fmt.Sprintf("字段 key %q 不合法：须以小写字母开头，只含小写字母、数字和下划线，最长 64 个字符", key))
			continue
		}
		if doc.byKey[key] != nil {
			errs = append(errs, fmt.Sprintf("字段 key %q 重复", key))
			continue
		}
		field := parseSchemaField(key, props[i], &errs)
		if field == nil {
			continue
		}
		doc.Fields = append(doc.Fields, field)
		doc.byKey[key] = field
	}

	if value, ok := top["required"]; ok {
		var required []string
		if err := json.Unmarshal(value, &required); err != nil {
			errs = append(errs, "required 必须是字符串数组")
		}
		seen := map[string]bool{}
		for _, key := range required {
			if seen[key] {
				errs = append(errs, fmt.Sprintf("required 中字段 %q 重复", key))
				continue
			}
			seen[key] = true
			field := doc.byKey[key]
			if field == nil {
				errs = append(errs, fmt.Sprintf("required 引用了不存在的字段 %q", key))
				continue
			}
			field.Required = true
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return doc, nil
}

func parseSchemaField(key string, raw json.RawMessage, errs *SchemaErrors) *SchemaField {
	prefix := "字段 " + key + "："
	var props map[string]json.RawMessage
	if err := json.Unmarshal(raw, &props); err != nil {
		*errs = append(*errs, prefix+"定义必须是对象")
		return nil
	}
	field := &SchemaField{Key: key}
	if err := json.Unmarshal(props["x-control"], &field.Control); err != nil || !isSchemaControl(field.Control) {
		*errs = append(*errs, prefix+"x-control 必须是 "+strings.Join(SchemaControls, "、")+" 之一")
		return nil
	}
	allowed := map[string]bool{"title": true, "description": true, "x-control": true, "type": true, "x-placeholder": true, "x-auto-fill": true, "x-fill-source": true}
	expectType := "string"
	switch field.Control {
	case SchemaControlText, SchemaControlTextarea:
		allowed["minLength"], allowed["maxLength"] = true, true
	case SchemaControlNumber:
		allowed["minimum"], allowed["maximum"], allowed["x-unit"] = true, true, true
		expectType = ""
	case SchemaControlURL:
		allowed["maxLength"] = true
	case SchemaControlDate, SchemaControlDatetime:
		allowed["format"] = true
	case SchemaControlBoolean:
		expectType = "boolean"
	case SchemaControlSelect:
		allowed["enum"], allowed["x-enum-labels"], allowed[schemaDictionaryKeyword] = true, true, true
	case SchemaControlMultiSelect:
		allowed["items"], allowed["uniqueItems"], allowed["x-enum-labels"], allowed["minItems"], allowed["maxItems"], allowed[schemaDictionaryKeyword] = true, true, true, true, true, true
		expectType = "array"
	}
	for _, name := range sortedRawKeys(props) {
		if !allowed[name] {
			*errs = append(*errs, fmt.Sprintf("%s控件 %s 不支持关键字 %q", prefix, field.Control, name))
		}
	}
	var typ string
	if err := json.Unmarshal(props["type"], &typ); err != nil {
		*errs = append(*errs, prefix+"必须声明 type")
	} else if expectType == "" {
		if typ != "number" && typ != "integer" {
			*errs = append(*errs, prefix+`数字控件的 type 必须为 "number" 或 "integer"`)
		}
		field.Integer = typ == "integer"
	} else if typ != expectType {
		*errs = append(*errs, fmt.Sprintf("%s控件 %s 的 type 必须为 %q", prefix, field.Control, expectType))
	}
	if value, ok := props["title"]; ok {
		field.Label = decodeSchemaText(value, key+".title", schemaMaxLabelRunes, errs)
	}
	if field.Label == "" {
		*errs = append(*errs, prefix+"必须填写 title（字段标签）")
	}
	if value, ok := props["description"]; ok {
		field.Description = decodeSchemaText(value, key+".description", schemaMaxDescRunes, errs)
	}
	if value, ok := props["x-placeholder"]; ok {
		field.Placeholder = decodeSchemaText(value, key+".x-placeholder", schemaMaxLabelRunes, errs)
	}

	optionLimit := schemaMaxOptions
	if value, ok := props[schemaDictionaryKeyword]; ok {
		var code string
		if json.Unmarshal(value, &code) != nil || !dictionaryCodePattern.MatchString(code) {
			*errs = append(*errs, prefix+"x-dictionary 必须为有效的字典编码")
		}
		optionLimit = schemaMaxDictionaryOptions
	}

	switch field.Control {
	case SchemaControlText, SchemaControlTextarea:
		field.MinLength = decodeSchemaInt(props, "minLength", prefix, errs)
		field.MaxLength = decodeSchemaInt(props, "maxLength", prefix, errs)
		if field.MaxLength != nil && *field.MaxLength > schemaHardTextMax {
			*errs = append(*errs, fmt.Sprintf("%smaxLength 不能超过 %d", prefix, schemaHardTextMax))
		}
		if field.MinLength != nil && field.MaxLength != nil && *field.MinLength > *field.MaxLength {
			*errs = append(*errs, prefix+"minLength 不能大于 maxLength")
		}
	case SchemaControlURL:
		field.MaxLength = decodeSchemaInt(props, "maxLength", prefix, errs)
		if field.MaxLength != nil && *field.MaxLength > schemaDefaultURLMax {
			*errs = append(*errs, fmt.Sprintf("%smaxLength 不能超过 %d", prefix, schemaDefaultURLMax))
		}
	case SchemaControlNumber:
		if value, ok := props["x-unit"]; ok {
			field.Unit = decodeSchemaText(value, key+".x-unit", schemaMaxUnitRunes, errs)
		}
		field.Minimum = decodeSchemaFloat(props, "minimum", prefix, errs)
		field.Maximum = decodeSchemaFloat(props, "maximum", prefix, errs)
		if field.Minimum != nil && field.Maximum != nil && *field.Minimum > *field.Maximum {
			*errs = append(*errs, prefix+"minimum 不能大于 maximum")
		}
	case SchemaControlDate, SchemaControlDatetime:
		want := "date"
		if field.Control == SchemaControlDatetime {
			want = "date-time"
		}
		var format string
		if json.Unmarshal(props["format"], &format) != nil || format != want {
			*errs = append(*errs, fmt.Sprintf("%s控件 %s 必须声明 format: %q", prefix, field.Control, want))
		}
	case SchemaControlSelect:
		field.Options = decodeSchemaOptions(props["enum"], props["x-enum-labels"], prefix, optionLimit, errs)
	case SchemaControlMultiSelect:
		var items map[string]json.RawMessage
		if err := json.Unmarshal(props["items"], &items); err != nil {
			*errs = append(*errs, prefix+"多选控件必须声明 items 对象")
			break
		}
		for _, name := range sortedRawKeys(items) {
			if name != "type" && name != "enum" {
				*errs = append(*errs, fmt.Sprintf("%sitems 不支持关键字 %q", prefix, name))
			}
		}
		var itemType string
		if json.Unmarshal(items["type"], &itemType) != nil || itemType != "string" {
			*errs = append(*errs, prefix+`items.type 必须为 "string"`)
		}
		var unique bool
		if json.Unmarshal(props["uniqueItems"], &unique) != nil || !unique {
			*errs = append(*errs, prefix+"多选控件必须声明 uniqueItems: true")
		}
		field.Options = decodeSchemaOptions(items["enum"], props["x-enum-labels"], prefix, optionLimit, errs)
		field.MinItems = decodeSchemaInt(props, "minItems", prefix, errs)
		field.MaxItems = decodeSchemaInt(props, "maxItems", prefix, errs)
		if field.MinItems != nil && field.MaxItems != nil && *field.MinItems > *field.MaxItems {
			*errs = append(*errs, prefix+"minItems 不能大于 maxItems")
		}
	}
	parseSchemaFill(field, props, prefix, errs)
	return field
}

func isSchemaControl(control string) bool {
	for _, item := range SchemaControls {
		if item == control {
			return true
		}
	}
	return false
}

// checkSchemaText rejects markup and control characters: schemas carry no
// HTML or script, labels are plain text.
func checkSchemaText(text string) bool {
	if strings.ContainsAny(text, "<>") {
		return false
	}
	for _, r := range text {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return false
		}
	}
	return true
}

func decodeSchemaText(raw json.RawMessage, name string, maxRunes int, errs *SchemaErrors) string {
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		*errs = append(*errs, name+" 必须是字符串")
		return ""
	}
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > maxRunes {
		*errs = append(*errs, fmt.Sprintf("%s 不能超过 %d 字", name, maxRunes))
	}
	if !checkSchemaText(text) {
		*errs = append(*errs, name+" 不能包含 HTML、脚本或控制字符")
	}
	return text
}

func decodeSchemaInt(props map[string]json.RawMessage, name, prefix string, errs *SchemaErrors) *int {
	raw, ok := props[name]
	if !ok {
		return nil
	}
	var value int
	if err := json.Unmarshal(raw, &value); err != nil || value < 0 {
		*errs = append(*errs, prefix+name+" 必须是非负整数")
		return nil
	}
	return &value
}

func decodeSchemaFloat(props map[string]json.RawMessage, name, prefix string, errs *SchemaErrors) *float64 {
	raw, ok := props[name]
	if !ok {
		return nil
	}
	var value float64
	if err := json.Unmarshal(raw, &value); err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		*errs = append(*errs, prefix+name+" 必须是有限数字")
		return nil
	}
	return &value
}

func decodeSchemaOptions(enumRaw, labelsRaw json.RawMessage, prefix string, optionLimit int, errs *SchemaErrors) []SchemaOption {
	var values []string
	if len(enumRaw) == 0 || json.Unmarshal(enumRaw, &values) != nil || len(values) == 0 {
		*errs = append(*errs, prefix+"选项 enum 必须是非空字符串数组")
		return nil
	}
	if len(values) > optionLimit {
		*errs = append(*errs, fmt.Sprintf("%s选项不能超过 %d 个", prefix, optionLimit))
	}
	var labels []string
	if len(labelsRaw) > 0 {
		if json.Unmarshal(labelsRaw, &labels) != nil || len(labels) != len(values) {
			*errs = append(*errs, prefix+"x-enum-labels 必须是与 enum 等长的字符串数组")
			labels = nil
		}
	}
	options := make([]SchemaOption, 0, len(values))
	seen := map[string]bool{}
	for i, value := range values {
		if strings.TrimSpace(value) == "" || value != strings.TrimSpace(value) {
			*errs = append(*errs, prefix+"选项值不能为空，且首尾不能有空格")
			continue
		}
		if utf8.RuneCountInString(value) > schemaMaxOptionRunes || !checkSchemaText(value) {
			*errs = append(*errs, fmt.Sprintf("%s选项值 %q 过长或包含不允许的字符", prefix, value))
			continue
		}
		if seen[value] {
			*errs = append(*errs, fmt.Sprintf("%s选项值 %q 重复", prefix, value))
			continue
		}
		seen[value] = true
		label := value
		if labels != nil {
			label = strings.TrimSpace(labels[i])
			if label == "" || utf8.RuneCountInString(label) > schemaMaxOptionRunes || !checkSchemaText(label) {
				*errs = append(*errs, fmt.Sprintf("%s选项 %q 的显示名称无效", prefix, value))
				label = value
			}
		}
		options = append(options, SchemaOption{Value: value, Label: label})
	}
	return options
}

func sortedRawKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// orderedObject decodes a JSON object keeping key order (Go maps do not).
// Duplicate keys are kept so the caller can reject them.
func orderedObject(raw json.RawMessage) ([]string, []json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil, fmt.Errorf("缺少 properties")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	token, err := dec.Token()
	if err != nil {
		return nil, nil, err
	}
	if delim, ok := token.(json.Delim); !ok || delim != '{' {
		return nil, nil, fmt.Errorf("不是对象")
	}
	keys := make([]string, 0)
	values := make([]json.RawMessage, 0)
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, nil, fmt.Errorf("字段名必须是字符串")
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, nil, err
		}
		keys = append(keys, key)
		values = append(values, value)
	}
	if _, err := dec.Token(); err != nil && err != io.EOF {
		return nil, nil, err
	}
	return keys, values, nil
}

// ValidateData checks extension values against the document and returns the
// normalized values: empty values are dropped, numbers are float64 (int64 for
// integer fields), dates are YYYY-MM-DD, date-times RFC 3339, multi-select
// values follow option order. Unknown keys are rejected.
func (d *SchemaDocument) ValidateData(values map[string]any) (map[string]any, error) {
	result := map[string]any{}
	errs := FieldErrors{}
	for key := range values {
		if d.Field(key) == nil {
			errs[key] = "不是当前分类的字段"
		}
	}
	for _, field := range d.Fields {
		value, empty, err := normalizeSchemaValue(field, values[field.Key])
		if err != nil {
			errs[field.Key] = err.Error()
			continue
		}
		if empty {
			if field.Required {
				errs[field.Key] = "为必填项"
			}
			continue
		}
		result[field.Key] = value
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return result, nil
}

// ValidateJSON validates stored ext_json and returns its normalized JSON.
func (d *SchemaDocument) ValidateJSON(raw string) (string, map[string]any, error) {
	values := map[string]any{}
	if strings.TrimSpace(raw) != "" {
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		if err := dec.Decode(&values); err != nil {
			return "", nil, fmt.Errorf("字段内容格式错误：%w", err)
		}
		if dec.More() {
			return "", nil, fmt.Errorf("字段内容格式错误")
		}
	}
	normalized, err := d.ValidateData(values)
	if err != nil {
		return "", nil, err
	}
	encoded, err := json.Marshal(normalized)
	if err != nil {
		return "", nil, err
	}
	return string(encoded), normalized, nil
}

func isEmptySchemaValue(value any) bool {
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []string:
		return len(v) == 0
	case []any:
		return len(v) == 0
	}
	return false
}

func normalizeSchemaValue(field *SchemaField, value any) (any, bool, error) {
	if isEmptySchemaValue(value) {
		return nil, true, nil
	}
	switch field.Control {
	case SchemaControlText, SchemaControlTextarea, SchemaControlSelect:
		text, ok := value.(string)
		if !ok {
			return nil, false, fmt.Errorf("必须是文本")
		}
		text = strings.TrimSpace(text)
		if field.Control == SchemaControlSelect {
			if !field.HasOption(text) {
				return nil, false, fmt.Errorf("不是有效选项")
			}
			return text, false, nil
		}
		size := utf8.RuneCountInString(text)
		maxLength := schemaDefaultTextMax
		if field.Control == SchemaControlTextarea {
			maxLength = schemaDefaultAreaMax
		}
		if field.MaxLength != nil {
			maxLength = *field.MaxLength
		}
		if size > maxLength {
			return nil, false, fmt.Errorf("不能超过 %d 字", maxLength)
		}
		if field.MinLength != nil && size < *field.MinLength {
			return nil, false, fmt.Errorf("不能少于 %d 字", *field.MinLength)
		}
		if field.Control == SchemaControlText && strings.ContainsAny(text, "\r\n") {
			return nil, false, fmt.Errorf("单行文本不能换行")
		}
		return text, false, nil
	case SchemaControlNumber:
		number, err := schemaNumber(value)
		if err != nil {
			return nil, false, err
		}
		if field.Minimum != nil && number < *field.Minimum {
			return nil, false, fmt.Errorf("不能小于 %s", formatSchemaFloat(*field.Minimum))
		}
		if field.Maximum != nil && number > *field.Maximum {
			return nil, false, fmt.Errorf("不能大于 %s", formatSchemaFloat(*field.Maximum))
		}
		if field.Integer {
			if number != math.Trunc(number) || math.Abs(number) > 1<<53 {
				return nil, false, fmt.Errorf("必须是整数")
			}
			return int64(number), false, nil
		}
		return number, false, nil
	case SchemaControlURL:
		text, ok := value.(string)
		if !ok {
			return nil, false, fmt.Errorf("必须是链接")
		}
		text = strings.TrimSpace(text)
		maxLength := schemaDefaultURLMax
		if field.MaxLength != nil {
			maxLength = *field.MaxLength
		}
		if utf8.RuneCountInString(text) > maxLength {
			return nil, false, fmt.Errorf("不能超过 %d 字", maxLength)
		}
		if !IsSchemaURL(text) {
			return nil, false, fmt.Errorf("须为 http:// 或 https:// 开头的有效链接")
		}
		return text, false, nil
	case SchemaControlDate:
		text, ok := value.(string)
		if !ok {
			return nil, false, fmt.Errorf("必须是日期")
		}
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(text))
		if err != nil {
			return nil, false, fmt.Errorf("日期格式须为 YYYY-MM-DD")
		}
		return parsed.Format("2006-01-02"), false, nil
	case SchemaControlDatetime:
		text, ok := value.(string)
		if !ok {
			return nil, false, fmt.Errorf("必须是日期时间")
		}
		parsed, err := parseSchemaDatetime(strings.TrimSpace(text))
		if err != nil {
			return nil, false, err
		}
		return parsed.Format(time.RFC3339), false, nil
	case SchemaControlBoolean:
		switch v := value.(type) {
		case bool:
			return v, false, nil
		case string:
			switch strings.TrimSpace(v) {
			case "true":
				return true, false, nil
			case "false":
				return false, false, nil
			}
		}
		return nil, false, fmt.Errorf("必须是“是”或“否”")
	case SchemaControlMultiSelect:
		selected, err := schemaStringList(value)
		if err != nil {
			return nil, false, err
		}
		if len(selected) == 0 {
			return nil, true, nil
		}
		picked := map[string]bool{}
		for _, item := range selected {
			if !field.HasOption(item) {
				return nil, false, fmt.Errorf("选项 %q 无效", item)
			}
			if picked[item] {
				return nil, false, fmt.Errorf("选项 %q 重复", item)
			}
			picked[item] = true
		}
		if field.MinItems != nil && len(picked) < *field.MinItems {
			return nil, false, fmt.Errorf("至少选择 %d 项", *field.MinItems)
		}
		if field.MaxItems != nil && len(picked) > *field.MaxItems {
			return nil, false, fmt.Errorf("最多选择 %d 项", *field.MaxItems)
		}
		ordered := make([]string, 0, len(picked))
		for _, option := range field.Options {
			if picked[option.Value] {
				ordered = append(ordered, option.Value)
			}
		}
		return ordered, false, nil
	}
	return nil, false, fmt.Errorf("控件类型不受支持")
}

// IsSchemaURL reports whether text is an absolute http or https link with a
// host and without spaces or control characters.
func IsSchemaURL(text string) bool {
	if text == "" || strings.ContainsFunc(text, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return false
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return false
	}
	return parsed.Scheme == "http" || parsed.Scheme == "https"
}

func schemaNumber(value any) (float64, error) {
	var number float64
	switch v := value.(type) {
	case float64:
		number = v
	case int:
		number = float64(v)
	case int64:
		number = float64(v)
	case json.Number:
		parsed, err := v.Float64()
		if err != nil {
			return 0, fmt.Errorf("必须是数字")
		}
		number = parsed
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return 0, fmt.Errorf("必须是数字")
		}
		number = parsed
	default:
		return 0, fmt.Errorf("必须是数字")
	}
	if math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, fmt.Errorf("必须是有限数字")
	}
	return number, nil
}

func formatSchemaFloat(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

// parseSchemaDatetime accepts RFC 3339 and the browser datetime-local value,
// which is read in the server's local time zone.
func parseSchemaDatetime(text string) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339, text); err == nil {
		return parsed, nil
	}
	for _, layout := range []string{schemaDatetimeLayout, schemaDatetimeLayoutS} {
		if parsed, err := time.ParseInLocation(layout, text, time.Local); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("日期时间格式不正确")
}

func schemaStringList(value any) ([]string, error) {
	switch v := value.(type) {
	case []string:
		return v, nil
	case []any:
		items := make([]string, 0, len(v))
		for _, item := range v {
			text, ok := item.(string)
			if !ok {
				return nil, fmt.Errorf("多选值必须是文本数组")
			}
			items = append(items, text)
		}
		return items, nil
	}
	return nil, fmt.Errorf("多选值必须是数组")
}
