// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"

	"github.com/xuri/excelize/v2"
)

// ImportMaxRows caps one import file; ImportMaxBytes caps the upload.
const (
	ImportMaxRows  = 2000
	ImportMaxBytes = 5 << 20
)

func newWorkbook(sheet string) (*excelize.File, string, int, error) {
	f := excelize.NewFile()
	if err := f.SetSheetName(f.GetSheetName(0), sheet); err != nil {
		_ = f.Close()
		return nil, "", 0, err
	}
	style, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		_ = f.Close()
		return nil, "", 0, err
	}
	return f, sheet, style, nil
}

func writeWorkbookRow(f *excelize.File, sheet string, row int, values []string) error {
	for i, value := range values {
		cell, err := excelize.CoordinatesToCellName(i+1, row)
		if err != nil {
			return err
		}
		// SetCellStr always writes a text cell, so a value starting with "="
		// is never stored as a formula.
		if err := f.SetCellStr(sheet, cell, value); err != nil {
			return err
		}
	}
	return nil
}

func finishWorkbook(f *excelize.File, sheet string, style, columns int) ([]byte, error) {
	defer f.Close()
	if columns > 0 {
		last, err := excelize.ColumnNumberToName(columns)
		if err != nil {
			return nil, err
		}
		if err := f.SetColWidth(sheet, "A", last, 18); err != nil {
			return nil, err
		}
		if err := f.SetRowStyle(sheet, 1, 1, style); err != nil {
			return nil, err
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// BuildListWorkbook writes the given columns of the rows into one sheet.
// Columns without a text function (for example a thumbnail) are skipped.
func BuildListWorkbook(sheet string, cols []*ListColumn, rows []any) ([]byte, error) {
	f, sheet, style, err := newWorkbook(sheet)
	if err != nil {
		return nil, err
	}
	exportCols := make([]*ListColumn, 0, len(cols))
	header := make([]string, 0, len(cols))
	for _, col := range cols {
		if col.Text == nil {
			continue
		}
		exportCols = append(exportCols, col)
		header = append(header, col.Label)
	}
	if err := writeWorkbookRow(f, sheet, 1, header); err != nil {
		_ = f.Close()
		return nil, err
	}
	values := make([]string, len(exportCols))
	for i, row := range rows {
		for j, col := range exportCols {
			values[j] = col.Text(row)
		}
		if err := writeWorkbookRow(f, sheet, i+2, values); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	return finishWorkbook(f, sheet, style, len(header))
}

// ExportColumns returns the columns written to an export: the visible columns
// in the user's order. A column naming ExportAlso (the fixed name column,
// whose page cell also shows the code) brings that column right after it
// when the user hides it.
func (c *ListColumns) ExportColumns() []*ListColumn {
	byKey := map[string]*ListColumn{}
	for _, choice := range c.Choices {
		byKey[choice.Key] = choice.ListColumn
	}
	out := make([]*ListColumn, 0, len(c.Visible)+1)
	for _, col := range c.Visible {
		out = append(out, col)
		if also := byKey[col.ExportAlso]; also != nil && !c.shown[also.Key] {
			out = append(out, also)
		}
	}
	return out
}

// ImportField is one column of an import template.
type ImportField struct {
	Key      string
	Label    string
	Required bool
}

// ImportRowError is one rejected row of an import.
type ImportRowError struct {
	Row    int
	Reason string
}

// ImportResult is the report of one import. Valid rows are imported; every
// rejected row is listed with its reason.
type ImportResult struct {
	Total   int
	Created int
	Pending int // created but waiting for approval
	Errors  []*ImportRowError
}

func (r *ImportResult) fail(row int, err error) {
	r.Errors = append(r.Errors, &ImportRowError{Row: row, Reason: err.Error()})
}

func (r *ImportResult) created(result *ApprovalCreateResult) {
	r.Created++
	if result != nil && result.Pending {
		r.Pending++
	}
}

// ImportTemplateWorkbook writes the header row of an import template. A
// required column is marked with *.
func ImportTemplateWorkbook(sheet string, fields []ImportField) ([]byte, error) {
	f, sheet, style, err := newWorkbook(sheet)
	if err != nil {
		return nil, err
	}
	header := make([]string, 0, len(fields))
	for _, field := range fields {
		label := field.Label
		if field.Required {
			label += "*"
		}
		header = append(header, label)
	}
	if err := writeWorkbookRow(f, sheet, 1, header); err != nil {
		_ = f.Close()
		return nil, err
	}
	return finishWorkbook(f, sheet, style, len(header))
}

type importRow struct {
	Line   int
	Values map[string]string
	// Extra holds the cells of header columns that are not template fields,
	// keyed by the trimmed header text. The material import matches them to
	// the category Schema fields by label or key.
	Extra map[string]string
}

// readImportRows reads the first sheet. Columns are matched by header label
// (a trailing * is ignored), so the column order of the file does not matter.
func readImportRows(r io.Reader, fields []ImportField) ([]*importRow, error) {
	f, err := excelize.OpenReader(io.LimitReader(r, ImportMaxBytes+1), excelize.Options{UnzipSizeLimit: 64 << 20, UnzipXMLSizeLimit: 32 << 20})
	if err != nil {
		return nil, errors.New("无法读取文件，请上传 .xlsx 格式的 Excel 文件")
	}
	defer f.Close()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return nil, errors.New("文件中没有工作表")
	}
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		return nil, errors.New("无法读取第一个工作表")
	}
	if len(rows) == 0 {
		return nil, errors.New("第一个工作表是空的")
	}
	byLabel := map[string]string{}
	for _, field := range fields {
		byLabel[field.Label] = field.Key
	}
	index := map[int]string{}
	extraIndex := map[int]string{}
	found := map[string]bool{}
	for i, title := range rows[0] {
		title = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(title), "*"))
		if key, ok := byLabel[title]; ok {
			index[i] = key
			found[key] = true
		} else if title != "" {
			extraIndex[i] = title
		}
	}
	missing := make([]string, 0)
	for _, field := range fields {
		if field.Required && !found[field.Key] {
			missing = append(missing, field.Label)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("表头缺少必填列：%s，请使用导入模板", strings.Join(missing, "、"))
	}
	out := make([]*importRow, 0, len(rows)-1)
	for i, cells := range rows[1:] {
		values, extra := map[string]string{}, map[string]string{}
		empty := true
		for j, cell := range cells {
			cell = strings.TrimSpace(cell)
			if key, ok := index[j]; ok {
				values[key] = cell
			} else if title, ok := extraIndex[j]; ok {
				extra[title] = cell
			} else {
				continue
			}
			if cell != "" {
				empty = false
			}
		}
		if empty {
			continue
		}
		out = append(out, &importRow{Line: i + 2, Values: values, Extra: extra})
	}
	if len(out) == 0 {
		return nil, errors.New("文件中没有数据行")
	}
	if len(out) > ImportMaxRows {
		return nil, fmt.Errorf("一次最多导入 %d 行，请拆分文件后再导入", ImportMaxRows)
	}
	return out, nil
}

func checkRequired(row *importRow, fields []ImportField) error {
	missing := make([]string, 0)
	for _, field := range fields {
		if field.Required && row.Values[field.Key] == "" {
			missing = append(missing, field.Label)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s 不能为空", strings.Join(missing, "、"))
	}
	return nil
}

func importUserID(ctx context.Context, name string) (int64, error) {
	if name == "" {
		return 0, nil
	}
	user, err := user_model.GetIndividualUserByName(ctx, name)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return 0, fmt.Errorf("负责人账号 %s 不存在", name)
		}
		return 0, err
	}
	return user.ID, nil
}

// CustomerImportFields are the columns of the customer import template.
var CustomerImportFields = []ImportField{
	{"customer_code", "客户编码", true},
	{"customer_name", "客户名称", true},
	{"country", "国家 / 地区", false},
	{"address", "地址", false},
	{"customer_type", "客户类型", false},
	{"cooperation_status", "合作状态", false},
	{"market", "市场", false},
	{"scale", "规模", false},
	{"owner", "负责人账号", false},
	{"remark", "备注", false},
}

// ImportCustomers creates one customer per valid row through ImportCustomer, so
// imported customers take effect without the create approval. Import only adds
// records: a row whose code already exists is rejected. Contacts are not
// imported; they are maintained on the customer detail page.
func ImportCustomers(ctx context.Context, doer *user_model.User, r io.Reader) (*ImportResult, error) {
	rows, err := readImportRows(r, CustomerImportFields)
	if err != nil {
		return nil, err
	}
	result := &ImportResult{Total: len(rows)}
	for _, row := range rows {
		if err := checkRequired(row, CustomerImportFields); err != nil {
			result.fail(row.Line, err)
			continue
		}
		v := row.Values
		ownerID, err := importUserID(ctx, v["owner"])
		if err != nil {
			result.fail(row.Line, err)
			continue
		}
		created, err := ImportCustomer(ctx, doer, CustomerInput{
			CustomerCode: v["customer_code"], CustomerName: v["customer_name"], Country: v["country"],
			Address: v["address"], OwnerID: ownerID, Status: "enabled", Remark: v["remark"],
			CustomerType: v["customer_type"], CooperationStatus: v["cooperation_status"], Market: v["market"], Scale: v["scale"],
		})
		if err != nil {
			result.fail(row.Line, err)
			continue
		}
		result.created(created)
	}
	return result, nil
}

// SupplierImportFields are the columns of the supplier import template.
var SupplierImportFields = []ImportField{
	{"supplier_code", "供应商编码", true},
	{"supplier_name", "供应商名称", true},
	{"remark", "备注", false},
}

// ImportSuppliers creates one supplier per valid row through CreateSupplier.
func ImportSuppliers(ctx context.Context, doer *user_model.User, r io.Reader) (*ImportResult, error) {
	rows, err := readImportRows(r, SupplierImportFields)
	if err != nil {
		return nil, err
	}
	result := &ImportResult{Total: len(rows)}
	for _, row := range rows {
		if err := checkRequired(row, SupplierImportFields); err != nil {
			result.fail(row.Line, err)
			continue
		}
		v := row.Values
		created, err := CreateSupplier(ctx, doer, SupplierInput{
			SupplierCode: v["supplier_code"], SupplierName: v["supplier_name"], Status: "enabled", Remark: v["remark"],
		})
		if err != nil {
			result.fail(row.Line, err)
			continue
		}
		result.created(created)
	}
	return result, nil
}

// MaterialImportFields returns the material import columns. The purchase
// columns are only offered to holders of odm:material:purchase-price.
func MaterialImportFields(withPurchase bool) []ImportField {
	fields := []ImportField{
		{"material_code", "物料编码", true},
		{"material_name", "物料名称", true},
		{"category_code", "分类编码", true},
		{"unit", "单位", true},
		{"specification", "规格", false},
		{"supplier_code", "供应商编码", false},
		{"supplier_material_code", "供应商物料编码", false},
		{"brand", "品牌", false},
		{"model", "型号", false},
		{"manufacturer", "制造商", false},
		{"remark", "备注", false},
	}
	if withPurchase {
		fields = append(fields,
			ImportField{"purchase_price", "采购价", false},
			ImportField{"currency", "币种", false},
			ImportField{"min_purchase_qty", "最小采购量", false},
			ImportField{"shelf_life_days", "保质期（天）", false},
			ImportField{"storage_condition", "贮存条件", false},
		)
	}
	return fields
}

func importSupplierID(ctx context.Context, code string) (int64, error) {
	if code == "" {
		return 0, nil
	}
	supplier := new(odm_model.Supplier)
	has, err := db.GetEngine(ctx).Where("supplier_code = ?", code).Get(supplier)
	if err != nil {
		return 0, err
	}
	if !has {
		return 0, fmt.Errorf("供应商编码 %s 不存在", code)
	}
	return supplier.ID, nil
}

func importNumber(label, raw string) (float64, error) {
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.ParseFloat(strings.ReplaceAll(raw, ",", ""), 64)
	if err != nil {
		return 0, fmt.Errorf("%s 不是有效数字", label)
	}
	return n, nil
}

// MaterialImportNotes explains the extension columns of the material import.
var MaterialImportNotes = []string{
	"扩展字段按物料分类当前生效的 Schema 导入：在模板后追加列，表头填写字段名称或字段标识（key），表头末尾的 * 可省略。",
	"单选、多选可填写选项名称或选项值，多选用逗号、顿号或分号分隔；是/否填写“是”或“否”；日期填写 YYYY-MM-DD；数字不带单位。",
	"未匹配到当前分类字段的列不导入；分类未配置生效 Schema 时只导入通用字段；扩展字段校验不通过的行整行不导入并列出原因。",
}

// importSchemaValue turns one import cell into the value form that
// SchemaDocument.ValidateData accepts. Option labels map to option values.
func importSchemaValue(field *SchemaField, cell string) any {
	optionValue := func(text string) string {
		text = strings.TrimSpace(text)
		for _, option := range field.Options {
			if option.Label == text {
				return option.Value
			}
		}
		return text
	}
	switch field.Control {
	case SchemaControlSelect:
		return optionValue(cell)
	case SchemaControlMultiSelect:
		parts := strings.FieldsFunc(cell, func(r rune) bool {
			return r == ',' || r == '，' || r == '、' || r == ';' || r == '；'
		})
		items := make([]string, 0, len(parts))
		for _, part := range parts {
			if part = strings.TrimSpace(part); part != "" {
				items = append(items, optionValue(part))
			}
		}
		return items
	case SchemaControlBoolean:
		switch strings.TrimSpace(cell) {
		case "是", "true", "TRUE", "1":
			return "true"
		case "否", "false", "FALSE", "0":
			return "false"
		}
	case SchemaControlNumber:
		return strings.ReplaceAll(cell, ",", "")
	}
	return cell
}

// importMaterialExt matches the extra columns of a row to the fields of the
// category's active material Schema. It returns nil values when the category
// has no active Schema; field errors name the field label.
func importMaterialExt(doc *SchemaDocument, extra map[string]string) (map[string]any, error) {
	if doc == nil {
		return nil, nil
	}
	values := map[string]any{}
	for _, field := range doc.Fields {
		cell, ok := extra[field.Label]
		if !ok {
			cell, ok = extra[field.Key]
		}
		if !ok || strings.TrimSpace(cell) == "" {
			continue
		}
		values[field.Key] = importSchemaValue(field, cell)
	}
	if _, err := doc.ValidateData(values); err != nil {
		var fieldErrs FieldErrors
		if errors.As(err, &fieldErrs) {
			parts := make([]string, 0, len(fieldErrs))
			for _, field := range doc.Fields {
				if msg, ok := fieldErrs[field.Key]; ok {
					parts = append(parts, "扩展字段「"+field.Label+"」"+msg)
				}
			}
			return nil, errors.New(strings.Join(parts, "；"))
		}
		return nil, err
	}
	return values, nil
}

// ImportMaterials creates one material per valid row through CreateMaterial.
// Extension columns are read against the active Schema of the row's category
// (MaterialImportNotes) and validated again by CreateMaterial.
func ImportMaterials(ctx context.Context, doer *user_model.User, r io.Reader, withPurchase bool) (*ImportResult, error) {
	fields := MaterialImportFields(withPurchase)
	rows, err := readImportRows(r, fields)
	if err != nil {
		return nil, err
	}
	result := &ImportResult{Total: len(rows)}
	schemas := map[int64]*SchemaDocument{}
	for _, row := range rows {
		if err := checkRequired(row, fields); err != nil {
			result.fail(row.Line, err)
			continue
		}
		v := row.Values
		category, err := odm_model.GetCategoryByCode(ctx, v["category_code"])
		if err != nil || category == nil {
			result.fail(row.Line, fmt.Errorf("分类编码 %s 不存在", v["category_code"]))
			continue
		}
		supplierID, err := importSupplierID(ctx, v["supplier_code"])
		if err != nil {
			result.fail(row.Line, err)
			continue
		}
		doc, cached := schemas[category.ID]
		if !cached {
			if doc, _, err = activeCatalogSchema(ctx, odm_model.SchemaObjectMaterial, category.ID); err != nil {
				result.fail(row.Line, err)
				continue
			}
			schemas[category.ID] = doc
		}
		extValues, err := importMaterialExt(doc, row.Extra)
		if err != nil {
			result.fail(row.Line, err)
			continue
		}
		input := MaterialInput{
			MaterialCode: v["material_code"], MaterialName: v["material_name"], CategoryID: category.ID,
			Specification: v["specification"], Unit: v["unit"], SupplierID: supplierID,
			SupplierMaterialCode: v["supplier_material_code"], Brand: v["brand"], Model: v["model"],
			Manufacturer: v["manufacturer"], Remark: v["remark"], Status: "enabled",
			ExtValues: extValues, CreatedBy: doer.ID,
		}
		if withPurchase {
			if input.PurchasePrice, err = importNumber("采购价", v["purchase_price"]); err == nil {
				input.MinPurchaseQty, err = importNumber("最小采购量", v["min_purchase_qty"])
			}
			if err == nil {
				var days float64
				days, err = importNumber("保质期（天）", v["shelf_life_days"])
				input.ShelfLifeDays = int(days)
			}
			if err != nil {
				result.fail(row.Line, err)
				continue
			}
			input.Currency = v["currency"]
			input.StorageCondition = v["storage_condition"]
		}
		if _, err := CreateMaterial(ctx, input); err != nil {
			result.fail(row.Line, err)
			continue
		}
		result.Created++
	}
	return result, nil
}
