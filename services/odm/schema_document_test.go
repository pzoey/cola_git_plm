// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/url"
	"testing"

	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// schemaTestJSON uses all eight controls. It is test data only, not a
// business configuration.
const schemaTestJSON = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "title": "测试分类",
  "additionalProperties": false,
  "required": ["sample_text", "sample_select"],
  "properties": {
    "sample_text": {"title": "单行", "x-control": "text", "type": "string", "maxLength": 10},
    "sample_area": {"title": "多行", "x-control": "textarea", "type": "string"},
    "sample_qty": {"title": "数量", "x-control": "number", "type": "integer", "minimum": 1, "maximum": 100},
    "sample_date": {"title": "日期", "x-control": "date", "type": "string", "format": "date"},
    "sample_time": {"title": "时间", "x-control": "datetime", "type": "string", "format": "date-time"},
    "sample_flag": {"title": "开关", "x-control": "boolean", "type": "boolean"},
    "sample_select": {"title": "单选", "x-control": "select", "type": "string", "enum": ["a", "b"], "x-enum-labels": ["甲", "乙"]},
    "sample_multi": {"title": "多选", "x-control": "multi_select", "type": "array", "items": {"type": "string", "enum": ["x", "y", "z"]}, "uniqueItems": true}
  }
}`

func mustParseTestSchema(t *testing.T, raw string) *SchemaDocument {
	t.Helper()
	doc, err := ParseSchemaDocument([]byte(raw))
	require.NoError(t, err)
	return doc
}

func TestParseSchemaDocumentKeepsOrderAndControls(t *testing.T) {
	doc := mustParseTestSchema(t, schemaTestJSON)
	keys := make([]string, 0, len(doc.Fields))
	for _, field := range doc.Fields {
		keys = append(keys, field.Key)
	}
	assert.Equal(t, []string{"sample_text", "sample_area", "sample_qty", "sample_date", "sample_time", "sample_flag", "sample_select", "sample_multi"}, keys)
	assert.True(t, doc.Field("sample_text").Required)
	assert.True(t, doc.Field("sample_qty").Integer)
	assert.Equal(t, "乙", doc.Field("sample_select").Options[1].Label)
	assert.Equal(t, "y", doc.Field("sample_multi").Options[1].Label, "missing labels fall back to values")
}

func TestParseSchemaDocumentRejectsUnsupportedContent(t *testing.T) {
	cases := map[string]string{
		"unknown top keyword":  `{"type":"object","additionalProperties":false,"properties":{},"$defs":{}}`,
		"open object":          `{"type":"object","properties":{}}`,
		"ref keyword":          `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"text","type":"string","$ref":"#/x"}}}`,
		"unknown control":      `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"file","type":"string"}}}`,
		"bad key":              `{"type":"object","additionalProperties":false,"properties":{"A-b":{"title":"x","x-control":"text","type":"string"}}}`,
		"pattern keyword":      `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"text","type":"string","pattern":".*"}}}`,
		"html in label":        `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"<script>","x-control":"text","type":"string"}}}`,
		"missing title":        `{"type":"object","additionalProperties":false,"properties":{"a_b":{"x-control":"text","type":"string"}}}`,
		"date without format":  `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"date","type":"string"}}}`,
		"multi without unique": `{"type":"object","additionalProperties":false,"properties":{"a_b":{"title":"x","x-control":"multi_select","type":"array","items":{"type":"string","enum":["a"]}}}}`,
		"required unknown key": `{"type":"object","additionalProperties":false,"required":["nope"],"properties":{}}`,
		"wrong dialect":        `{"$schema":"http://json-schema.org/draft-07/schema#","type":"object","additionalProperties":false,"properties":{}}`,
		"not json":             `{`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := ParseSchemaDocument([]byte(raw))
			require.Error(t, err)
		})
	}
}

func TestSchemaValidateData(t *testing.T) {
	doc := mustParseTestSchema(t, schemaTestJSON)
	values, err := doc.ValidateData(map[string]any{
		"sample_text":   " 你好 ",
		"sample_qty":    "12",
		"sample_date":   "2026-11-27",
		"sample_time":   "2026-11-27T10:00:00+08:00",
		"sample_flag":   "true",
		"sample_select": "b",
		"sample_multi":  []string{"z", "x"},
		"sample_area":   "",
	})
	require.NoError(t, err)
	assert.Equal(t, "你好", values["sample_text"])
	assert.Equal(t, int64(12), values["sample_qty"])
	assert.Equal(t, true, values["sample_flag"])
	assert.Equal(t, []string{"x", "z"}, values["sample_multi"], "multi-select keeps option order")
	_, hasArea := values["sample_area"]
	assert.False(t, hasArea, "empty values are dropped")

	_, err = doc.ValidateData(map[string]any{"sample_text": "a", "sample_select": "c", "sample_qty": 0.5, "unknown": "x"})
	var fieldErrs FieldErrors
	require.ErrorAs(t, err, &fieldErrs)
	assert.Contains(t, fieldErrs, "sample_select")
	assert.Contains(t, fieldErrs, "sample_qty")
	assert.Contains(t, fieldErrs, "unknown")

	_, err = doc.ValidateData(map[string]any{})
	require.ErrorAs(t, err, &fieldErrs)
	assert.Contains(t, fieldErrs, "sample_text")
	assert.Contains(t, fieldErrs, "sample_select")

	normalized, _, err := doc.ValidateJSON(`{"sample_text":"a","sample_select":"a","sample_qty":3}`)
	require.NoError(t, err)
	assert.JSONEq(t, `{"sample_text":"a","sample_select":"a","sample_qty":3}`, normalized)
	_, _, err = doc.ValidateJSON(`{"sample_text":"a","sample_select":"a"} {}`)
	require.Error(t, err)
}

func TestSchemaFormRoundTrip(t *testing.T) {
	doc := mustParseTestSchema(t, schemaTestJSON)
	form := url.Values{}
	form.Set("ext.sample_text", "abc")
	form.Set("ext.sample_select", "a")
	form.Add("ext.sample_multi", "y")
	form.Set("ext.forged", "1")
	values := doc.ReadForm(form, SchemaFormPrefix)
	assert.NotContains(t, values, "forged")
	assert.Equal(t, []string{"forged"}, doc.UnknownFormKeys(form, SchemaFormPrefix))
	normalized, err := doc.ValidateData(values)
	require.NoError(t, err)
	fields := doc.FormFields(SchemaFormPrefix, normalized, nil)
	require.Len(t, fields, len(doc.Fields))
	assert.Equal(t, "ext.sample_text", fields[0].Name)
	assert.Equal(t, "abc", fields[0].Value)
	assert.True(t, fields[7].Options[1].Selected)
}

func TestFieldCatalogAndReferences(t *testing.T) {
	doc := mustParseTestSchema(t, schemaTestJSON)
	category := &SchemaCategory{ObjectType: odm_model.SchemaObjectRequirement, ID: 7, Code: "sample", Name: "示例"}
	catalog, err := BuildFieldCatalog(odm_model.SchemaObjectRequirement, category, 2, doc)
	require.NoError(t, err)
	assert.Equal(t, FieldSourceCommon, catalog.Field("title").Source)
	multi := catalog.Field("sample_multi")
	require.NotNil(t, multi)
	assert.Equal(t, FieldSourceExtension, multi.Source)
	assert.True(t, multi.Nullable)
	assert.Equal(t, []string{OperatorContains, OperatorNotContains, OperatorIsEmpty, OperatorIsNotEmpty}, multi.Operators)
	assert.False(t, catalog.Field("sample_text").Nullable)

	ref := FieldReference{ObjectType: odm_model.SchemaObjectRequirement, CategoryID: 7, SchemaVersion: 2,
		Key: "sample_qty", Source: FieldSourceExtension, FieldType: SchemaControlNumber, Operator: OperatorGte, Value: 3.0}
	_, err = ValidateFieldReferenceInCatalog(catalog, ref)
	require.NoError(t, err)

	bad := ref
	bad.Operator = OperatorContains
	_, err = ValidateFieldReferenceInCatalog(catalog, bad)
	require.Error(t, err, "operator outside the whitelist")
	bad = ref
	bad.FieldType = SchemaControlText
	_, err = ValidateFieldReferenceInCatalog(catalog, bad)
	require.Error(t, err, "type snapshot mismatch")
	bad = ref
	bad.Key = "missing"
	_, err = ValidateFieldReferenceInCatalog(catalog, bad)
	require.Error(t, err, "unknown key")
	bad = ref
	bad.CategoryID = 8
	_, err = ValidateFieldReferenceInCatalog(catalog, bad)
	require.Error(t, err, "other category")
	bad = ref
	bad.Operator, bad.Value = OperatorIsEmpty, 1
	_, err = ValidateFieldReferenceInCatalog(catalog, bad)
	require.Error(t, err, "is_empty takes no value")

	selectRef := FieldReference{ObjectType: odm_model.SchemaObjectRequirement, CategoryID: 7, SchemaVersion: 2,
		Key: "sample_select", Source: FieldSourceExtension, FieldType: SchemaControlSelect, Operator: OperatorEq, Value: "c"}
	_, err = ValidateFieldReferenceInCatalog(catalog, selectRef)
	require.Error(t, err, "value outside the options")
}

func TestSchemaKeyConflictWithCommonField(t *testing.T) {
	doc := mustParseTestSchema(t, `{"type":"object","additionalProperties":false,"properties":{"title":{"title":"标题","x-control":"text","type":"string"}}}`)
	require.Error(t, CheckSchemaKeyConflicts(odm_model.SchemaObjectRequirement, doc))
	_, err := BuildFieldCatalog(odm_model.SchemaObjectRequirement, nil, 1, doc)
	require.Error(t, err)
	_, _, _, err = ValidateSchemaJSON(odm_model.SchemaObjectRequirement, `{"type":"object","additionalProperties":false,"properties":{"status":{"title":"状态","x-control":"text","type":"string"}}}`)
	require.Error(t, err)
}

func TestCompareSchemaDocuments(t *testing.T) {
	v1 := mustParseTestSchema(t, schemaTestJSON)
	changedType := mustParseTestSchema(t, `{"type":"object","additionalProperties":false,"properties":{"sample_qty":{"title":"数量","x-control":"text","type":"string"}}}`)
	blocking, warnings := CompareSchemaDocuments([]*SchemaDocument{v1}, changedType)
	assert.Len(t, blocking, 1)
	assert.NotEmpty(t, warnings, "removed fields are reported")

	fewerOptions := mustParseTestSchema(t, `{"type":"object","additionalProperties":false,"required":["sample_text"],"properties":{
		"sample_text":{"title":"单行","x-control":"text","type":"string"},
		"sample_select":{"title":"单选","x-control":"select","type":"string","enum":["a"]}}}`)
	blocking, warnings = CompareSchemaDocuments([]*SchemaDocument{v1}, fewerOptions)
	assert.Empty(t, blocking)
	assert.NotEmpty(t, warnings)
}

func TestStandardSchemaFilesAreValid(t *testing.T) {
	files, err := LoadStandardSchemaFiles()
	require.NoError(t, err)
	codes := map[string]bool{}
	for _, file := range files {
		codes[file.ObjectType+"/"+file.CategoryCode] = true
	}
	assert.True(t, codes["task/approval"])
	assert.True(t, codes["task/work"])
	assert.True(t, codes["requirement/material_inquiry"])
}

func TestOperatorsForFieldTypeReturnsCopy(t *testing.T) {
	ops := OperatorsForFieldType(SchemaControlText)
	ops[0] = "changed"
	assert.Equal(t, OperatorEq, OperatorsForFieldType(SchemaControlText)[0])
}
