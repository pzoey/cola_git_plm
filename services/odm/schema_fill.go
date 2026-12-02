// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// Create-time default values of category Schema fields (PRD §26.3, SDD §26.8).
//
// A field may opt in with x-auto-fill and x-fill-source. The source is either
// a fixed value checked against the field type, or a relation path starting
// at the requirement, walked along published physical associations, for
// example requirement.lead.product_version.id. Defaults only fill empty
// fields; 0 and false already count as filled. When a path expands to several
// source records, template generation creates one planned task per record.

const (
	SchemaFillFixed    = "fixed"
	SchemaFillRelation = "relation"

	FillObjectRequirement    = "requirement"
	FillObjectLead           = "lead"
	FillObjectCustomer       = "customer"
	FillObjectProject        = "project"
	FillObjectProduct        = "product"
	FillObjectProductVersion = "product_version"
	FillObjectBrand          = "brand"
	// FillObjectBOM is a BOM line chosen as an inquiry source of the
	// requirement (T09, odm_work_item_bom). requirement.bom is a
	// many-relation; template generation creates one task per chosen line
	// (source FillObjectBOM). Tasks of lines with the same material refer to
	// the same processing inquiry, so one material still has one open
	// inquiry.
	FillObjectBOM      = odm_model.InquiryTaskSourceObject
	FillObjectMaterial = "material"

	projectTaskTitleMaxRunes  = 255
	processTaskTitleSeparator = "-"
)

// SchemaRelationField is a readable terminal field of a relation object.
type SchemaRelationField struct {
	Key       string `json:"key"`
	Label     string `json:"label"`
	ValueType string `json:"value_type"`
}

// SchemaRelationEdge is a physical association from one object to another.
type SchemaRelationEdge struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Target string `json:"target"`
	Many   bool   `json:"many"`
}

// SchemaRelationObject is one object in the first-version relation catalog.
type SchemaRelationObject struct {
	Key       string                `json:"key"`
	Label     string                `json:"label"`
	Fields    []SchemaRelationField `json:"fields"`
	Relations []SchemaRelationEdge  `json:"relations,omitempty"`
}

// SchemaFillSourceRef is one already determined source record.
type SchemaFillSourceRef struct {
	Object string
	ID     int64
}

// SchemaFillContext is the already determined business context of a create.
type SchemaFillContext struct {
	Doer        *user_model.User
	Requirement *odm_model.ProjectRequirement
	// Lead is a lead already chosen at the create entry (the lead detail
	// registration page). Linked leads of a saved requirement are also read
	// from odm_work_item_lead.
	Lead *odm_model.Lead
	// Pinned limits a many-relation to this record when generating one task
	// of an expanded source set.
	Pinned *SchemaFillSourceRef
	// BOMIDs are BOM lines already chosen at the create entry and checked by
	// the caller, used before the requirement is saved. Lines of a saved
	// requirement are also read from odm_work_item_bom.
	BOMIDs []int64
}

func fillIDField(label string) SchemaRelationField {
	return SchemaRelationField{Key: "id", Label: label + " ID", ValueType: SchemaControlNumber}
}

// SchemaRelationCatalog is the whitelist of objects, fields and associations
// that a fill path may use. T09 adds the chosen BOM lines of the requirement
// (requirement.bom, many) and their material and configuration version.
func SchemaRelationCatalog() []SchemaRelationObject {
	return []SchemaRelationObject{
		{
			Key: FillObjectRequirement, Label: "工作事项",
			Fields: []SchemaRelationField{
				fillIDField("工作事项"),
				{Key: "requirement_code", Label: "工作事项编号", ValueType: SchemaControlText},
				{Key: "title", Label: "工作事项标题", ValueType: SchemaControlText},
			},
			Relations: []SchemaRelationEdge{
				{Key: "customer", Label: "客户", Target: FillObjectCustomer},
				{Key: "project", Label: "机会点", Target: FillObjectProject},
				{Key: "product_version", Label: "产品版本", Target: FillObjectProductVersion},
				{Key: "lead", Label: "线索", Target: FillObjectLead, Many: true},
				{Key: "bom", Label: "待询价 BOM 明细", Target: FillObjectBOM, Many: true},
			},
		},
		{
			Key: FillObjectLead, Label: "线索",
			Fields: []SchemaRelationField{
				fillIDField("线索"),
				{Key: "lead_code", Label: "线索编号", ValueType: SchemaControlText},
				{Key: "name", Label: "线索名称", ValueType: SchemaControlText},
				{Key: "product_category", Label: "产品品类", ValueType: SchemaControlText},
				{Key: "product_form", Label: "产品形态", ValueType: SchemaControlText},
				{Key: "capacity_spec", Label: "容量规格", ValueType: SchemaControlText},
				{Key: "packaging", Label: "包材要求", ValueType: SchemaControlText},
				{Key: "first_order_quantity", Label: "首批订单量", ValueType: SchemaControlNumber},
				{Key: "annual_quantity", Label: "预估年采购量", ValueType: SchemaControlNumber},
				{Key: "target_quantity", Label: "目标数量", ValueType: SchemaControlNumber},
				{Key: "expected_close_at", Label: "预计成交时间", ValueType: SchemaControlDatetime},
			},
			Relations: []SchemaRelationEdge{
				{Key: "customer", Label: "客户", Target: FillObjectCustomer},
				{Key: "project", Label: "机会点", Target: FillObjectProject},
				// product_version keeps its published meaning (the legacy
				// version of the lead); product is the bound repository (§24.7).
				{Key: "product_version", Label: "产品版本", Target: FillObjectProductVersion},
				{Key: "product", Label: "产品仓库", Target: FillObjectProduct},
				{Key: "brand", Label: "品牌", Target: FillObjectBrand},
			},
		},
		{
			Key: FillObjectCustomer, Label: "客户",
			Fields: []SchemaRelationField{
				fillIDField("客户"),
				{Key: "customer_code", Label: "客户编码", ValueType: SchemaControlText},
				{Key: "customer_name", Label: "客户名称", ValueType: SchemaControlText},
			},
		},
		{
			Key: FillObjectProject, Label: "机会点",
			Fields: []SchemaRelationField{
				fillIDField("机会点"),
				{Key: "project_code", Label: "机会点编码", ValueType: SchemaControlText},
				{Key: "project_name", Label: "机会点名称", ValueType: SchemaControlText},
			},
		},
		{
			Key: FillObjectProduct, Label: "产品",
			Fields: []SchemaRelationField{
				fillIDField("产品"),
				{Key: "product_code", Label: "产品编码", ValueType: SchemaControlText},
				{Key: "product_name", Label: "产品名称", ValueType: SchemaControlText},
			},
		},
		{
			Key: FillObjectProductVersion, Label: "产品版本",
			Fields: []SchemaRelationField{
				fillIDField("产品版本"),
				{Key: "version_code", Label: "版本编码", ValueType: SchemaControlText},
				{Key: "version_name", Label: "版本名称", ValueType: SchemaControlText},
				{Key: "branch_name", Label: "分支名称", ValueType: SchemaControlText},
			},
			Relations: []SchemaRelationEdge{
				{Key: "product", Label: "产品", Target: FillObjectProduct},
			},
		},
		{
			Key: FillObjectBrand, Label: "品牌",
			Fields: []SchemaRelationField{
				fillIDField("品牌"),
				{Key: "brand_name", Label: "品牌名称", ValueType: SchemaControlText},
			},
		},
		{
			Key: FillObjectBOM, Label: "BOM 明细",
			Fields: []SchemaRelationField{
				fillIDField("BOM 明细"),
				// Quantity is an exact decimal kept as text.
				{Key: "quantity", Label: "用量", ValueType: SchemaControlText},
				{Key: "unit", Label: "单位", ValueType: SchemaControlText},
			},
			Relations: []SchemaRelationEdge{
				{Key: "material", Label: "物料", Target: FillObjectMaterial},
				{Key: "product_version", Label: "配置版本", Target: FillObjectProductVersion},
			},
		},
		{
			Key: FillObjectMaterial, Label: "物料",
			Fields: []SchemaRelationField{
				fillIDField("物料"),
				{Key: "material_code", Label: "物料编码", ValueType: SchemaControlText},
				{Key: "material_name", Label: "物料名称", ValueType: SchemaControlText},
				{Key: "specification", Label: "规格", ValueType: SchemaControlText},
				{Key: "model", Label: "型号", ValueType: SchemaControlText},
				{Key: "unit", Label: "单位", ValueType: SchemaControlText},
			},
		},
	}
}

func schemaRelationObject(key string) *SchemaRelationObject {
	for i, item := range SchemaRelationCatalog() {
		if item.Key == key {
			itemCopy := SchemaRelationCatalog()[i]
			return &itemCopy
		}
	}
	return nil
}

func (o *SchemaRelationObject) field(key string) *SchemaRelationField {
	if o == nil {
		return nil
	}
	for i := range o.Fields {
		if o.Fields[i].Key == key {
			return &o.Fields[i]
		}
	}
	return nil
}

func (o *SchemaRelationObject) relation(key string) *SchemaRelationEdge {
	if o == nil {
		return nil
	}
	for i := range o.Relations {
		if o.Relations[i].Key == key {
			return &o.Relations[i]
		}
	}
	return nil
}

type schemaFillPath struct {
	Raw      string
	Segments []string
	ManyAt   string
	EndType  string
	EndLabel string
}

func parseSchemaFillPath(path string) (*schemaFillPath, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("关联路径不能为空")
	}
	if strings.ContainsAny(path, " \t\r\n") || strings.Contains(path, "..") {
		return nil, fmt.Errorf("关联路径格式不正确")
	}
	parts := strings.Split(path, ".")
	if len(parts) < 2 {
		return nil, fmt.Errorf("关联路径至少包含起点和末端字段")
	}
	for _, part := range parts {
		if !schemaKeyPattern.MatchString(part) {
			return nil, fmt.Errorf("关联路径含有非法标识 %q", part)
		}
	}
	if parts[0] != FillObjectRequirement {
		return nil, fmt.Errorf("关联路径必须以 requirement 为起点")
	}
	current := schemaRelationObject(FillObjectRequirement)
	if current == nil {
		return nil, fmt.Errorf("关联起点不存在")
	}
	parsed := &schemaFillPath{Raw: path, Segments: parts}
	for i, part := range parts[1:] {
		isLast := i == len(parts)-2
		if isLast {
			field := current.field(part)
			if field == nil {
				return nil, fmt.Errorf("路径 %s 的末端字段 %q 不在可用来源中", path, part)
			}
			parsed.EndType, parsed.EndLabel = field.ValueType, field.Label
			return parsed, nil
		}
		edge := current.relation(part)
		if edge == nil {
			return nil, fmt.Errorf("路径 %s 中的关系 %q 不在可用来源中", path, part)
		}
		if edge.Many && parsed.ManyAt == "" {
			parsed.ManyAt = strings.Join(parts[:i+2], ".")
		}
		current = schemaRelationObject(edge.Target)
		if current == nil {
			return nil, fmt.Errorf("路径 %s 的关系 %q 指向未知对象", path, part)
		}
	}
	return nil, fmt.Errorf("关联路径 %s 不完整", path)
}

func fillTypesCompatible(control, valueType string) bool {
	switch control {
	case SchemaControlText, SchemaControlTextarea, SchemaControlSelect:
		return valueType == SchemaControlText || valueType == SchemaControlNumber || valueType == SchemaControlDate || valueType == SchemaControlDatetime
	case SchemaControlNumber:
		return valueType == SchemaControlNumber
	case SchemaControlDate:
		return valueType == SchemaControlDate
	case SchemaControlDatetime:
		return valueType == SchemaControlDate || valueType == SchemaControlDatetime
	case SchemaControlBoolean:
		return valueType == SchemaControlBoolean
	case SchemaControlMultiSelect:
		return false
	case SchemaControlURL:
		return valueType == SchemaControlText
	default:
		return control == valueType
	}
}

type rawSchemaFillSource struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value"`
	Path  string          `json:"path"`
}

func parseSchemaFill(field *SchemaField, props map[string]json.RawMessage, prefix string, errs *SchemaErrors) {
	if field == nil {
		return
	}
	_, hasFill := props["x-auto-fill"]
	_, hasSource := props["x-fill-source"]
	if hasFill {
		if err := json.Unmarshal(props["x-auto-fill"], &field.AutoFill); err != nil {
			*errs = append(*errs, prefix+"x-auto-fill 必须是布尔值")
			return
		}
	}
	if field.AutoFill && !hasSource {
		*errs = append(*errs, prefix+"启用默认填入时必须配置 x-fill-source")
		return
	}
	if !field.AutoFill && hasSource {
		*errs = append(*errs, prefix+"未启用默认填入时不能配置 x-fill-source")
		return
	}
	if !hasSource {
		return
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(props["x-fill-source"], &raw); err != nil {
		*errs = append(*errs, prefix+"x-fill-source 必须是对象")
		return
	}
	allowed := map[string]bool{"type": true, "value": true, "path": true}
	for _, name := range sortedRawKeys(raw) {
		if !allowed[name] {
			*errs = append(*errs, prefix+"x-fill-source 不支持关键字 "+strconv.Quote(name))
		}
	}
	var source rawSchemaFillSource
	if err := json.Unmarshal(props["x-fill-source"], &source); err != nil {
		*errs = append(*errs, prefix+"x-fill-source 格式不正确")
		return
	}
	switch source.Type {
	case SchemaFillFixed:
		if len(source.Value) == 0 || string(source.Value) == "null" {
			*errs = append(*errs, prefix+"固定值不能为空")
			return
		}
		if strings.TrimSpace(source.Path) != "" {
			*errs = append(*errs, prefix+"固定值不能同时配置 path")
		}
		var value any
		if err := json.Unmarshal(source.Value, &value); err != nil {
			*errs = append(*errs, prefix+"固定值不是合法 JSON")
			return
		}
		normalized, empty, err := normalizeSchemaValue(field, value)
		if err != nil {
			*errs = append(*errs, prefix+"固定值："+err.Error())
			return
		}
		if empty {
			*errs = append(*errs, prefix+"固定值不能为空")
			return
		}
		field.FillType, field.FillValue = SchemaFillFixed, normalized
	case SchemaFillRelation:
		if len(source.Value) > 0 && string(source.Value) != "null" {
			*errs = append(*errs, prefix+"关联值不能同时配置 value")
		}
		parsed, err := parseSchemaFillPath(source.Path)
		if err != nil {
			*errs = append(*errs, prefix+err.Error())
			return
		}
		if field.Control == SchemaControlMultiSelect {
			*errs = append(*errs, prefix+"多选控件第一版只支持固定值，不能使用关联路径")
			return
		}
		if !fillTypesCompatible(field.Control, parsed.EndType) {
			*errs = append(*errs, fmt.Sprintf("%s关联路径末端「%s」的类型与控件 %s 不符", prefix, parsed.EndLabel, SchemaControlLabel(field.Control)))
			return
		}
		field.FillType, field.FillPath = SchemaFillRelation, parsed.Raw
	default:
		*errs = append(*errs, prefix+`x-fill-source.type 必须是 "fixed" 或 "relation"`)
	}
}

func schemaAutoFillFields(doc *SchemaDocument) []*SchemaField {
	if doc == nil {
		return nil
	}
	fields := make([]*SchemaField, 0)
	for _, field := range doc.Fields {
		if field != nil && field.AutoFill {
			fields = append(fields, field)
		}
	}
	return fields
}

func schemaFillRelationPaths(doc *SchemaDocument) []string {
	paths := make([]string, 0)
	for _, field := range schemaAutoFillFields(doc) {
		if field.FillType == SchemaFillRelation && field.FillPath != "" {
			paths = append(paths, field.FillPath)
		}
	}
	return paths
}

// commonManyFillPrefix returns the shared many-relation prefix of the paths,
// or an empty string when every path is single-valued. Two unrelated many
// collections in the same document are rejected.
func commonManyFillPrefix(paths []string) (string, error) {
	prefix := ""
	for _, path := range paths {
		parsed, err := parseSchemaFillPath(path)
		if err != nil {
			return "", err
		}
		if parsed.ManyAt == "" {
			continue
		}
		if prefix == "" {
			prefix = parsed.ManyAt
			continue
		}
		if prefix != parsed.ManyAt {
			return "", fmt.Errorf("同一模板项的默认填入配置了互不关联的多条来源集合（%s 与 %s），请调整规则", prefix, parsed.ManyAt)
		}
	}
	return prefix, nil
}

// ResolveSchemaFillSources returns the source records a template item should
// expand into. A document with only fixed values and single-record paths
// yields one empty source (the requirement itself). A many-relation with no
// available records returns an empty list; the caller decides whether that
// is an error (a required auto-fill field) or whether the item is skipped.
func ResolveSchemaFillSources(ctx context.Context, fill *SchemaFillContext, doc *SchemaDocument) ([]SchemaFillSourceRef, error) {
	paths := schemaFillRelationPaths(doc)
	prefix, err := commonManyFillPrefix(paths)
	if err != nil {
		return nil, err
	}
	if prefix == "" {
		return []SchemaFillSourceRef{{}}, nil
	}
	switch prefix {
	case "requirement.lead":
	case "requirement.bom":
		// One source per chosen BOM line (T09): a material chosen in several
		// versions gets one task per line; the tasks share the material's
		// processing inquiry.
		records, err := listFillBOMs(ctx, fill)
		if err != nil {
			return nil, err
		}
		sources := make([]SchemaFillSourceRef, 0, len(records))
		seen := map[int64]bool{}
		for _, record := range records {
			if record.ID <= 0 || seen[record.ID] {
				continue
			}
			seen[record.ID] = true
			sources = append(sources, SchemaFillSourceRef{Object: FillObjectBOM, ID: record.ID})
		}
		sort.Slice(sources, func(i, j int) bool { return sources[i].ID < sources[j].ID })
		return sources, nil
	default:
		return nil, fmt.Errorf("来源集合 %s 暂不支持", prefix)
	}
	leads, err := listFillLeads(ctx, fill)
	if err != nil {
		return nil, err
	}
	sources := make([]SchemaFillSourceRef, 0, len(leads))
	seen := map[int64]bool{}
	for _, lead := range leads {
		if lead == nil || lead.ID <= 0 || seen[lead.ID] {
			continue
		}
		seen[lead.ID] = true
		sources = append(sources, SchemaFillSourceRef{Object: FillObjectLead, ID: lead.ID})
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].ID < sources[j].ID })
	return sources, nil
}

// RequiredSchemaFillFields reports the required auto-fill fields of the
// document, used when a many-relation matches no source records.
func RequiredSchemaFillFields(doc *SchemaDocument) []*SchemaField {
	fields := make([]*SchemaField, 0)
	for _, field := range schemaAutoFillFields(doc) {
		if field.Required {
			fields = append(fields, field)
		}
	}
	return fields
}

func formatRequiredFillFields(fields []*SchemaField) string {
	parts := make([]string, 0, len(fields))
	for _, field := range fields {
		label := field.Label
		if label == "" {
			label = field.Key
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, "、")
}

// ApplySchemaDefaults writes auto-fill values into empty keys of values.
// Already filled values, including numeric zero and boolean false, are kept
// and still subject to later validation. Missing sources of required fields
// are reported with the field label.
func ApplySchemaDefaults(ctx context.Context, fill *SchemaFillContext, doc *SchemaDocument, values map[string]any) error {
	if doc == nil {
		return nil
	}
	if values == nil {
		return fmt.Errorf("字段取值不能为空")
	}
	errs := FieldErrors{}
	for _, field := range schemaAutoFillFields(doc) {
		if _, empty, _ := normalizeSchemaValue(field, values[field.Key]); !empty {
			continue
		}
		value, empty, err := resolveSchemaFillValue(ctx, fill, field)
		if err != nil {
			errs[field.Key] = err.Error()
			continue
		}
		if empty {
			if field.Required {
				errs[field.Key] = "为必填项，默认填入缺少可用的来源"
			}
			continue
		}
		values[field.Key] = value
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// PreviewSchemaDefaults returns auto-fill values for a create form. Missing
// or unreadable sources are skipped so the page can still render.
func PreviewSchemaDefaults(ctx context.Context, fill *SchemaFillContext, doc *SchemaDocument) map[string]any {
	values := map[string]any{}
	if doc == nil {
		return values
	}
	for _, field := range schemaAutoFillFields(doc) {
		value, empty, err := resolveSchemaFillValue(ctx, fill, field)
		if err != nil || empty {
			continue
		}
		values[field.Key] = value
	}
	return values
}

func resolveSchemaFillValue(ctx context.Context, fill *SchemaFillContext, field *SchemaField) (any, bool, error) {
	if field == nil || !field.AutoFill {
		return nil, true, nil
	}
	switch field.FillType {
	case SchemaFillFixed:
		return field.FillValue, isEmptySchemaValue(field.FillValue), nil
	case SchemaFillRelation:
		value, err := resolveRelationFillValue(ctx, fill, field)
		if err != nil {
			return nil, true, err
		}
		if isEmptySchemaValue(value) {
			return nil, true, nil
		}
		normalized, empty, err := normalizeSchemaValue(field, value)
		if err != nil {
			return nil, true, fmt.Errorf("来源值类型不符：%w", err)
		}
		return normalized, empty, nil
	default:
		return nil, true, fmt.Errorf("未配置填入来源")
	}
}

func resolveRelationFillValue(ctx context.Context, fill *SchemaFillContext, field *SchemaField) (any, error) {
	parsed, err := parseSchemaFillPath(field.FillPath)
	if err != nil {
		return nil, err
	}
	records, err := walkFillPath(ctx, fill, parsed)
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return nil, nil
	}
	if len(records) > 1 && parsed.ManyAt != "" && (fill == nil || fill.Pinned == nil) {
		// A many-path without a pinned source is used only to resolve the
		// source set. Value resolution happens per pinned source.
		return nil, fmt.Errorf("关联路径匹配到多条来源记录，请按来源分别生成")
	}
	end := parsed.Segments[len(parsed.Segments)-1]
	return records[0].Values[end], nil
}

type fillRecord struct {
	Object string
	ID     int64
	Values map[string]any
	Lead   *odm_model.Lead
}

func walkFillPath(ctx context.Context, fill *SchemaFillContext, parsed *schemaFillPath) ([]fillRecord, error) {
	if fill == nil || fill.Requirement == nil {
		return nil, fmt.Errorf("缺少工作事项创建上下文")
	}
	current := []fillRecord{{
		Object: FillObjectRequirement,
		ID:     fill.Requirement.ID,
		Values: requirementFillValues(fill.Requirement),
	}}
	// Walk every relation segment; the last segment is a field and is not walked.
	for _, part := range parsed.Segments[1 : len(parsed.Segments)-1] {
		next := make([]fillRecord, 0)
		seen := map[string]bool{}
		for _, record := range current {
			children, err := followFillRelation(ctx, fill, record, part)
			if err != nil {
				return nil, err
			}
			for _, child := range children {
				key := child.Object + ":" + strconv.FormatInt(child.ID, 10)
				if child.ID > 0 && seen[key] {
					continue
				}
				if child.ID > 0 {
					seen[key] = true
				}
				next = append(next, child)
			}
		}
		current = next
		if len(current) == 0 {
			return nil, nil
		}
	}
	return current, nil
}

func followFillRelation(ctx context.Context, fill *SchemaFillContext, record fillRecord, key string) ([]fillRecord, error) {
	object := schemaRelationObject(record.Object)
	if object == nil {
		return nil, fmt.Errorf("未知来源对象 %s", record.Object)
	}
	edge := object.relation(key)
	if edge == nil {
		return nil, fmt.Errorf("对象 %s 没有关系 %s", record.Object, key)
	}
	switch {
	case record.Object == FillObjectRequirement && key == "lead":
		leads, err := listFillLeads(ctx, fill)
		if err != nil {
			return nil, err
		}
		records := make([]fillRecord, 0, len(leads))
		for _, lead := range leads {
			records = append(records, leadFillRecord(lead))
		}
		return records, nil
	case record.Object == FillObjectRequirement && key == "customer":
		return loadFillCustomer(ctx, fill, fill.Requirement.CustomerID)
	case record.Object == FillObjectRequirement && key == "project":
		return loadFillProject(ctx, fill, fill.Requirement.ProjectID)
	case record.Object == FillObjectRequirement && key == "product_version":
		return loadFillProductVersion(ctx, fill, fill.Requirement.ProductVersionID)
	case record.Object == FillObjectLead && key == "customer":
		if record.Lead == nil {
			return nil, nil
		}
		return loadFillCustomer(ctx, fill, record.Lead.CustomerID)
	case record.Object == FillObjectLead && key == "project":
		if record.Lead == nil {
			return nil, nil
		}
		return loadFillProject(ctx, fill, record.Lead.ProjectID)
	case record.Object == FillObjectLead && key == "product_version":
		if record.Lead == nil {
			return nil, nil
		}
		return loadFillProductVersion(ctx, fill, record.Lead.ProductVersionID)
	case record.Object == FillObjectLead && key == "product":
		if record.Lead == nil {
			return nil, nil
		}
		return loadFillProduct(ctx, fill, record.Lead.ProductID)
	case record.Object == FillObjectLead && key == "brand":
		if record.Lead == nil {
			return nil, nil
		}
		return loadFillBrand(ctx, fill, record.Lead.BrandID)
	case record.Object == FillObjectProductVersion && key == "product":
		productID, _ := record.Values["product_id"].(int64)
		return loadFillProduct(ctx, fill, productID)
	case record.Object == FillObjectRequirement && key == "bom":
		return listFillBOMs(ctx, fill)
	case record.Object == FillObjectBOM && key == "material":
		materialID, _ := record.Values["material_id"].(int64)
		return loadFillMaterial(ctx, materialID)
	case record.Object == FillObjectBOM && key == "product_version":
		versionID, _ := record.Values["product_version_id"].(int64)
		return loadFillProductVersion(ctx, fill, versionID)
	default:
		return nil, fmt.Errorf("关系 %s.%s 暂未实现", record.Object, key)
	}
}

func listFillLeads(ctx context.Context, fill *SchemaFillContext) ([]*odm_model.Lead, error) {
	if fill == nil {
		return nil, fmt.Errorf("缺少创建上下文")
	}
	if fill.Pinned != nil && fill.Pinned.Object == FillObjectLead {
		if fill.Pinned.ID <= 0 {
			return nil, nil
		}
		lead, err := GetReadableLead(ctx, fill.Doer, fill.Pinned.ID)
		if err != nil {
			if isFillPermissionError(err) {
				return nil, fmt.Errorf("无权读取来源线索")
			}
			return nil, fmt.Errorf("来源线索无效：%w", err)
		}
		return []*odm_model.Lead{lead}, nil
	}
	seen := map[int64]bool{}
	leads := make([]*odm_model.Lead, 0)
	add := func(lead *odm_model.Lead, err error) error {
		if err != nil {
			if isFillPermissionError(err) {
				return fmt.Errorf("无权读取来源线索")
			}
			return fmt.Errorf("来源线索无效：%w", err)
		}
		if lead == nil || lead.ID <= 0 || seen[lead.ID] {
			return nil
		}
		seen[lead.ID] = true
		leads = append(leads, lead)
		return nil
	}
	if fill.Lead != nil {
		lead, err := GetReadableLead(ctx, fill.Doer, fill.Lead.ID)
		if err := add(lead, err); err != nil {
			return nil, err
		}
	}
	if fill.Requirement != nil && fill.Requirement.ID > 0 {
		ids, err := odm_model.ListLeadIDsByRequirement(ctx, fill.Requirement.ID)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			lead, err := GetReadableLead(ctx, fill.Doer, id)
			if err := add(lead, err); err != nil {
				return nil, err
			}
		}
	}
	sort.Slice(leads, func(i, j int) bool { return leads[i].ID < leads[j].ID })
	return leads, nil
}

// listFillBOMs returns the chosen BOM lines of the requirement as fill
// records, ordered by BOM line ID: the lines chosen at the entry
// (fill.BOMIDs) and those saved in odm_work_item_bom. When the task of one
// line is generated (Pinned BOM line), only that line is returned, so
// material, version and quantity come from it.
// A saved line uses its snapshot, so a line later removed from the formal
// BOM still resolves; an unsaved line is read from the formal BOM. The
// line's configuration version must be readable by the doer.
func listFillBOMs(ctx context.Context, fill *SchemaFillContext) ([]fillRecord, error) {
	if fill == nil {
		return nil, fmt.Errorf("缺少创建上下文")
	}
	saved := map[int64]*odm_model.RequirementBOM{}
	ids := make([]int64, 0)
	if fill.Requirement != nil && fill.Requirement.ID > 0 {
		rows, err := odm_model.ListRequirementBOMs(ctx, fill.Requirement.ID)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			saved[row.BomID] = row
			ids = append(ids, row.BomID)
		}
	}
	ids = append(ids, fill.BOMIDs...)
	pinnedBOM := int64(0)
	if fill.Pinned != nil && fill.Pinned.Object == FillObjectBOM {
		if fill.Pinned.ID <= 0 {
			return nil, nil
		}
		pinnedBOM = fill.Pinned.ID
	}
	records := make([]fillRecord, 0, len(ids))
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		if pinnedBOM > 0 && id != pinnedBOM {
			continue
		}
		row := saved[id]
		if row == nil {
			line, err := odm_model.GetBOMByID(ctx, id)
			if err != nil {
				return nil, fmt.Errorf("来源 BOM 明细无效：%w", err)
			}
			row = &odm_model.RequirementBOM{
				BomID: line.ID, ProductVersionID: line.ProductVersionID, MaterialID: line.MaterialID,
				Quantity: line.Quantity, Unit: line.Unit,
			}
		}
		if row.ProductVersionID > 0 {
			if err := EnsureCanReadProductVersionData(ctx, fill.Doer, row.ProductVersionID); err != nil {
				if isFillPermissionError(err) || IsErrProductNotExist(err) {
					return nil, fmt.Errorf("无权读取来源 BOM 明细")
				}
				return nil, fmt.Errorf("来源 BOM 明细无效：%w", err)
			}
		}
		records = append(records, fillRecord{
			Object: FillObjectBOM, ID: row.BomID,
			Values: map[string]any{
				"id": row.BomID, "quantity": row.Quantity, "unit": row.Unit,
				"product_version_id": row.ProductVersionID, "material_id": row.MaterialID,
			},
		})
	}
	sort.Slice(records, func(i, j int) bool { return records[i].ID < records[j].ID })
	return records, nil
}

func loadFillMaterial(ctx context.Context, id int64) ([]fillRecord, error) {
	if id <= 0 {
		return nil, nil
	}
	material, err := odm_model.GetMaterialByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("来源物料无效：%w", err)
	}
	return []fillRecord{{
		Object: FillObjectMaterial, ID: material.ID,
		Values: map[string]any{
			"id": material.ID, "material_code": material.MaterialCode, "material_name": material.MaterialName,
			"specification": material.Specification, "model": material.Model, "unit": material.Unit,
		},
	}}, nil
}

func isFillPermissionError(err error) bool {
	if err == nil {
		return false
	}
	if err == ErrDataScopeDenied {
		return true
	}
	return strings.Contains(err.Error(), "无权")
}

func requirementFillValues(item *odm_model.ProjectRequirement) map[string]any {
	if item == nil {
		return map[string]any{}
	}
	return map[string]any{
		"id": item.ID, "requirement_code": item.RequirementCode, "title": item.Title,
	}
}

func leadFillRecord(lead *odm_model.Lead) fillRecord {
	values := map[string]any{}
	if lead == nil {
		return fillRecord{Object: FillObjectLead, Values: values}
	}
	values = map[string]any{
		"id": lead.ID, "lead_code": lead.LeadCode, "name": lead.Name,
		"product_category": lead.ProductCategory, "product_form": lead.ProductForm,
		"capacity_spec": lead.CapacitySpec, "packaging": lead.Packaging,
		"first_order_quantity": int64(lead.FirstOrderQuantity),
		"annual_quantity":      int64(lead.AnnualQuantity),
		"target_quantity":      int64(lead.TargetQuantity),
	}
	if lead.ExpectedCloseAt != nil && !lead.ExpectedCloseAt.IsZero() {
		values["expected_close_at"] = lead.ExpectedCloseAt.Format(time.RFC3339)
	}
	return fillRecord{Object: FillObjectLead, ID: lead.ID, Values: values, Lead: lead}
}

func loadFillCustomer(ctx context.Context, fill *SchemaFillContext, id int64) ([]fillRecord, error) {
	if id <= 0 {
		return nil, nil
	}
	customer, err := GetCustomerForUser(ctx, fill.Doer, id)
	if err != nil {
		if isFillPermissionError(err) {
			return nil, fmt.Errorf("无权读取来源客户")
		}
		return nil, fmt.Errorf("来源客户无效：%w", err)
	}
	return []fillRecord{{
		Object: FillObjectCustomer, ID: customer.ID,
		Values: map[string]any{"id": customer.ID, "customer_code": customer.CustomerCode, "customer_name": customer.CustomerName},
	}}, nil
}

func loadFillProject(ctx context.Context, fill *SchemaFillContext, id int64) ([]fillRecord, error) {
	if id <= 0 {
		return nil, nil
	}
	if err := EnsureCanReadProject(ctx, fill.Doer, id); err != nil {
		if isFillPermissionError(err) {
			return nil, fmt.Errorf("无权读取来源机会点")
		}
		return nil, fmt.Errorf("来源机会点无效：%w", err)
	}
	project, err := odm_model.GetProjectByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("来源机会点无效：%w", err)
	}
	return []fillRecord{{
		Object: FillObjectProject, ID: project.ID,
		Values: map[string]any{"id": project.ID, "project_code": project.ProjectCode, "project_name": project.ProjectName},
	}}, nil
}

func loadFillProductVersion(ctx context.Context, fill *SchemaFillContext, id int64) ([]fillRecord, error) {
	if id <= 0 {
		return nil, nil
	}
	if err := EnsureCanReadProductVersionData(ctx, fill.Doer, id); err != nil {
		if isFillPermissionError(err) {
			return nil, fmt.Errorf("无权读取来源产品版本")
		}
		return nil, fmt.Errorf("来源产品版本无效：%w", err)
	}
	version, err := odm_model.GetProductVersionByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("来源产品版本无效：%w", err)
	}
	return []fillRecord{{
		Object: FillObjectProductVersion, ID: version.ID,
		Values: map[string]any{
			"id": version.ID, "version_code": version.VersionCode, "version_name": version.VersionName,
			"branch_name": version.BranchName, "product_id": version.ProductID,
		},
	}}, nil
}

func loadFillProduct(ctx context.Context, fill *SchemaFillContext, id int64) ([]fillRecord, error) {
	if id <= 0 {
		return nil, nil
	}
	product, err := GetProduct(ctx, fill.Doer, id)
	if err != nil {
		if isFillPermissionError(err) {
			return nil, fmt.Errorf("无权读取来源产品")
		}
		return nil, fmt.Errorf("来源产品无效：%w", err)
	}
	return []fillRecord{{
		Object: FillObjectProduct, ID: product.ID,
		Values: map[string]any{"id": product.ID, "product_code": product.ProductCode, "product_name": product.ProductName},
	}}, nil
}

func loadFillBrand(ctx context.Context, fill *SchemaFillContext, id int64) ([]fillRecord, error) {
	if id <= 0 {
		return nil, nil
	}
	brand, err := GetBrandForUser(ctx, fill.Doer, id)
	if err != nil {
		if isFillPermissionError(err) {
			return nil, fmt.Errorf("无权读取来源品牌")
		}
		return nil, fmt.Errorf("来源品牌无效：%w", err)
	}
	return []fillRecord{{
		Object: FillObjectBrand, ID: brand.ID,
		Values: map[string]any{"id": brand.ID, "brand_name": brand.BrandName},
	}}, nil
}

// ValidateDataForCreate validates extension values. When deferRequired is
// set, required fields that were not configured for auto-fill may stay empty
// (they are completed before release). Auto-fill fields are always checked.
func (d *SchemaDocument) ValidateDataForCreate(values map[string]any, deferRequired bool) (map[string]any, error) {
	if d == nil {
		if len(values) > 0 {
			return nil, fieldConfigError(errors.New("category schema version has no fields"))
		}
		return map[string]any{}, nil
	}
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
			if field.Required && (!deferRequired || field.AutoFill) {
				if field.AutoFill {
					errs[field.Key] = "为必填项，默认填入缺少可用的来源"
				} else {
					errs[field.Key] = "为必填项"
				}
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

func encodeExtJSON(values map[string]any) (string, error) {
	if len(values) == 0 {
		return "", nil
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "", fmt.Errorf("保存字段内容失败：%w", err)
	}
	return string(encoded), nil
}

// processSourceTaskTitle builds the title of a generated action item. When
// the item is expanded from a many-relation source (even if only one record
// matched), the title is "模板项标题-来源对象显示名". Only the object that
// caused the split is appended; other related objects are not. Items without
// a many-relation keep the original title. The result is clipped to the task
// title column length.
func processSourceTaskTitle(ctx context.Context, itemTitle string, source SchemaFillSourceRef) string {
	itemTitle = strings.TrimSpace(itemTitle)
	if source.Object == "" || source.ID <= 0 {
		return clipRunes(itemTitle, projectTaskTitleMaxRunes)
	}
	return joinProcessSourceTaskTitle(itemTitle, fillSourceDisplayName(ctx, source.Object, source.ID))
}

func joinProcessSourceTaskTitle(itemTitle, sourceName string) string {
	itemTitle = strings.TrimSpace(itemTitle)
	sourceName = strings.TrimSpace(sourceName)
	if sourceName == "" {
		return clipRunes(itemTitle, projectTaskTitleMaxRunes)
	}
	// Keep as much of the template title as possible, then "-", then as much
	// of the source name as still fits. Reserve one rune for the separator
	// and one for the name.
	if utf8.RuneCountInString(itemTitle)+utf8.RuneCountInString(processTaskTitleSeparator)+utf8.RuneCountInString(sourceName) <= projectTaskTitleMaxRunes {
		return itemTitle + processTaskTitleSeparator + sourceName
	}
	maxBase := projectTaskTitleMaxRunes - utf8.RuneCountInString(processTaskTitleSeparator) - 1
	if maxBase < 0 {
		maxBase = 0
	}
	itemTitle = clipRunes(itemTitle, maxBase)
	remain := projectTaskTitleMaxRunes - utf8.RuneCountInString(itemTitle) - utf8.RuneCountInString(processTaskTitleSeparator)
	if remain < 0 {
		remain = 0
	}
	return itemTitle + processTaskTitleSeparator + clipRunes(sourceName, remain)
}

func clipRunes(text string, max int) string {
	if max <= 0 || text == "" {
		return ""
	}
	if utf8.RuneCountInString(text) <= max {
		return text
	}
	runes := []rune(text)
	return string(runes[:max])
}

type schemaFillSourceNamer func(ctx context.Context, id int64) (name, code string, err error)

func fillSourceFallback(name, code string, id int64) string {
	if label := strings.TrimSpace(name); label != "" {
		return label
	}
	if label := strings.TrimSpace(code); label != "" {
		return label
	}
	if id > 0 {
		return strconv.FormatInt(id, 10)
	}
	return ""
}

// fillSourceNamers maps a source object to its display name and business
// number. A material inquiry task is split by BOM line (T09), so its title
// is "模板项标题-物料名（版本标签）"; see fillBOMSourceName.
var fillSourceNamers = map[string]schemaFillSourceNamer{
	FillObjectLead:           fillLeadSourceName,
	FillObjectCustomer:       fillCustomerSourceName,
	FillObjectProject:        fillProjectSourceName,
	FillObjectProduct:        fillProductSourceName,
	FillObjectProductVersion: fillProductVersionSourceName,
	FillObjectBrand:          fillBrandSourceName,
	FillObjectMaterial:       fillMaterialSourceName,
	FillObjectBOM:            fillBOMSourceName,
}

func fillSourceDisplayName(ctx context.Context, object string, id int64) string {
	if id <= 0 {
		return ""
	}
	if namer := fillSourceNamers[object]; namer != nil {
		name, code, err := namer(ctx, id)
		if err == nil {
			if label := fillSourceFallback(name, code, 0); label != "" {
				return label
			}
		}
	}
	return fillSourceFallback("", "", id)
}

func fillLeadSourceName(ctx context.Context, id int64) (string, string, error) {
	lead, err := odm_model.GetLeadByID(ctx, id)
	if err != nil {
		return "", "", err
	}
	return lead.Name, lead.LeadCode, nil
}

func fillCustomerSourceName(ctx context.Context, id int64) (string, string, error) {
	customer, err := odm_model.GetCustomerByID(ctx, id)
	if err != nil {
		return "", "", err
	}
	return customer.CustomerName, customer.CustomerCode, nil
}

func fillProjectSourceName(ctx context.Context, id int64) (string, string, error) {
	project, err := odm_model.GetProjectByID(ctx, id)
	if err != nil {
		return "", "", err
	}
	return project.ProjectName, project.ProjectCode, nil
}

func fillProductSourceName(ctx context.Context, id int64) (string, string, error) {
	product, err := odm_model.GetProductByID(ctx, id)
	if err != nil {
		return "", "", err
	}
	return product.ProductName, product.ProductCode, nil
}

func fillProductVersionSourceName(ctx context.Context, id int64) (string, string, error) {
	version, err := odm_model.GetProductVersionByID(ctx, id)
	if err != nil {
		return "", "", err
	}
	name := version.VersionName
	if strings.TrimSpace(name) == "" {
		name = version.VersionCode
	}
	return name, version.VersionCode, nil
}

func fillBrandSourceName(ctx context.Context, id int64) (string, string, error) {
	brand, err := odm_model.GetBrandByID(ctx, id)
	if err != nil {
		return "", "", err
	}
	return brand.BrandName, "", nil
}

func fillMaterialSourceName(ctx context.Context, id int64) (string, string, error) {
	material, err := odm_model.GetMaterialByID(ctx, id)
	if err != nil {
		return "", "", err
	}
	return material.MaterialName, material.MaterialCode, nil
}

// fillBOMSourceName names a BOM line after its material and configuration
// version: "物料名（版本标签）" (material code when the name is empty). When
// the version cannot be read only the material is used. A line no longer in
// the formal BOM falls back to the snapshot of any requirement that chose it.
func fillBOMSourceName(ctx context.Context, id int64) (string, string, error) {
	materialID, versionID := int64(0), int64(0)
	if line, err := odm_model.GetBOMByID(ctx, id); err == nil {
		materialID, versionID = line.MaterialID, line.ProductVersionID
	} else {
		row, findErr := odm_model.GetRequirementBOMSnapshot(ctx, id)
		if findErr != nil || row == nil {
			return "", "", err
		}
		materialID, versionID = row.MaterialID, row.ProductVersionID
	}
	name, code, err := fillMaterialSourceName(ctx, materialID)
	if err != nil {
		return "", "", err
	}
	label := fillSourceFallback(name, code, 0)
	if label == "" || versionID <= 0 {
		return name, code, nil
	}
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil {
		return name, code, nil
	}
	if versionLabel := strings.TrimSpace(productVersionLabel(version)); versionLabel != "" {
		return label + "（" + versionLabel + "）", code, nil
	}
	return name, code, nil
}
