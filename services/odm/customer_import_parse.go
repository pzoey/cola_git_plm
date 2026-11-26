// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/transform"
)

const (
	// customerImportMaxRows bounds one upload so the preview stays usable and a
	// single transaction does not grow without limit.
	customerImportMaxRows = 5000
	customerImportMaxCols = 200
)

// CustomerImportField describes one target field of the import wizard. Key is
// the canonical name used in mapping JSON and preview values.
type CustomerImportField struct {
	Key      string
	Label    string
	Required bool
	// Aliases are header names recognised by automatic matching.
	Aliases []string
}

// CustomerImportFields is the ordered field list of the wizard.
var CustomerImportFields = []CustomerImportField{
	{Key: "customer_code", Label: "客户编码", Required: true, Aliases: []string{"客户代码", "客户编号", "客户编码", "编码", "code", "customer_code"}},
	{Key: "customer_name", Label: "客户名称", Required: true, Aliases: []string{"客户全称", "客户名称", "公司名称", "customer_name", "name"}},
	{Key: "customer_short_name", Label: "客户简称", Aliases: []string{"客户简称", "简称", "short_name"}},
	{Key: "customer_type", Label: "客户类型", Aliases: []string{"客户类型", "customer_type"}},
	{Key: "cooperation_status", Label: "合作状态", Aliases: []string{"合作状态", "合作情况", "cooperation_status"}},
	{Key: "market", Label: "所属市场", Aliases: []string{"所属市场", "市场", "market"}},
	{Key: "scale", Label: "规模", Aliases: []string{"规模", "客户规模", "scale"}},
	{Key: "customer_nature", Label: "客户性质", Aliases: []string{"客户性质", "customer_nature"}},
	{Key: "industry", Label: "所属行业", Aliases: []string{"行业", "所属行业", "industry"}},
	{Key: "customer_level", Label: "客户等级", Aliases: []string{"客户级别", "客户等级", "customer_level"}},
	{Key: "enterprise_scale", Label: "企业规模", Aliases: []string{"公司规模", "企业规模", "enterprise_scale"}},
	{Key: "country", Label: "国家/地区", Aliases: []string{"所属国别", "国家", "国别", "country"}},
	{Key: "province", Label: "省份", Aliases: []string{"省份", "省", "province"}},
	{Key: "city", Label: "城市", Aliases: []string{"市", "城市", "city"}},
	{Key: "address", Label: "公司地址", Aliases: []string{"公司地址", "地址", "address"}},
	{Key: "website", Label: "公司网址", Aliases: []string{"公司网址", "网址", "website"}},
	{Key: "contact_name", Label: "联系人", Aliases: []string{"负责人", "联系人", "contact_name"}},
	{Key: "contact_phone", Label: "联系电话", Aliases: []string{"电话", "联系电话", "手机", "contact_phone"}},
	{Key: "contact_email", Label: "联系邮箱", Aliases: []string{"邮箱", "联系邮箱", "email", "contact_email"}},
	{Key: "annual_revenue", Label: "年营业额（元）", Aliases: []string{"年营业额", "annual_revenue"}},
	{Key: "employee_count", Label: "员工人数", Aliases: []string{"公司员工人数", "员工人数", "员工数", "employee_count"}},
	{Key: "annual_purchase_amount", Label: "年采购金额（元）", Aliases: []string{"采购金额", "年采购金额", "annual_purchase_amount"}},
	{Key: "annual_purchase_quantity", Label: "年采购数量", Aliases: []string{"采购数量", "年采购数量", "annual_purchase_quantity"}},
	{Key: "cooperation_years", Label: "合作年限", Aliases: []string{"公司成立年限", "合作年限", "cooperation_years"}},
	{Key: "major_suppliers", Label: "主要供应商", Aliases: []string{"其他供应商", "主要供应商", "major_suppliers"}},
	{Key: "major_purchase_categories", Label: "主要采购类别", Aliases: []string{"主要供应类别", "主要采购类别", "major_purchase_categories"}},
	{Key: "source", Label: "客户来源", Aliases: []string{"客户来源", "来源", "source"}},
	{Key: "sales_region", Label: "销售区域", Aliases: []string{"销售区域", "区域", "sales_region"}},
	{Key: "owner", Label: "客户负责人", Aliases: []string{"客户所有人", "负责人", "客户负责人", "owner"}},
	{Key: "parent", Label: "上级客户", Aliases: []string{"上级客户", "母公司", "parent"}},
	{Key: "external_id", Label: "原系统ID", Aliases: []string{"id", "ID", "原系统id", "外部id", "external_id"}},
	{Key: "status", Label: "状态", Aliases: []string{"状态", "status"}},
	{Key: "remark", Label: "备注", Aliases: []string{"备注", "remark", "description"}},
}

// CustomerImportFieldKeys is the set of accepted mapping targets.
func customerImportFieldByKey(key string) (CustomerImportField, bool) {
	for _, field := range CustomerImportFields {
		if field.Key == key {
			return field, true
		}
	}
	return CustomerImportField{}, false
}

// parseCustomerImportFile detects the format and returns the header row and the
// data rows, each as header -> cell text.
func parseCustomerImportFile(filename string, data []byte) ([]string, []map[string]string, error) {
	if len(data) == 0 {
		return nil, nil, fmt.Errorf("文件内容为空")
	}
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".csv", ".txt":
		return parseCustomerImportCSV(data)
	case ".xlsx":
		return parseCustomerImportXLSX(data)
	case ".xls":
		return nil, nil, fmt.Errorf("暂不支持旧版 .xls，请另存为 .xlsx 或 .csv 后上传")
	default:
		return nil, nil, fmt.Errorf("仅支持 CSV 或 XLSX 文件")
	}
}

func parseCustomerImportCSV(data []byte) ([]string, []map[string]string, error) {
	text, err := decodeImportText(data)
	if err != nil {
		return nil, nil, err
	}
	reader := csv.NewReader(strings.NewReader(text))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("解析 CSV 失败: %w", err)
	}
	return recordsToTable(records)
}

// decodeImportText strips the BOM and converts GB18030 input to UTF-8 so an
// export from Excel in a Chinese locale still imports.
func decodeImportText(data []byte) (string, error) {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})
	if utf8.Valid(data) {
		return string(data), nil
	}
	converted, _, err := transform.Bytes(simplifiedchinese.GB18030.NewDecoder(), data)
	if err != nil {
		return "", fmt.Errorf("文件编码无法识别，请另存为 UTF-8 CSV 后重试")
	}
	return string(converted), nil
}

func recordsToTable(records [][]string) ([]string, []map[string]string, error) {
	if len(records) < 2 {
		return nil, nil, fmt.Errorf("文件没有数据行")
	}
	header := make([]string, 0, len(records[0]))
	seen := make(map[string]bool, len(records[0]))
	for index, cell := range records[0] {
		name := strings.TrimSpace(strings.TrimPrefix(cell, "\ufeff"))
		if name == "" {
			name = fmt.Sprintf("第%d列", index+1)
		}
		if seen[name] {
			name = fmt.Sprintf("%s(%d)", name, index+1)
		}
		seen[name] = true
		header = append(header, name)
	}
	if len(header) > customerImportMaxCols {
		return nil, nil, fmt.Errorf("列数超过 %d，请拆分文件后再导入", customerImportMaxCols)
	}

	rows := make([]map[string]string, 0, len(records)-1)
	for _, record := range records[1:] {
		row := make(map[string]string, len(header))
		empty := true
		for index, name := range header {
			value := ""
			if index < len(record) {
				value = strings.TrimSpace(record[index])
			}
			if value != "" {
				empty = false
			}
			row[name] = value
		}
		if empty {
			continue
		}
		rows = append(rows, row)
		if len(rows) > customerImportMaxRows {
			return nil, nil, fmt.Errorf("数据超过 %d 行，请拆分文件后再导入", customerImportMaxRows)
		}
	}
	if len(rows) == 0 {
		return nil, nil, fmt.Errorf("文件没有有效数据行")
	}
	return header, rows, nil
}

// parseCustomerImportXLSX reads the first worksheet of an xlsx file. It supports
// shared strings, inline strings and numbers, which covers the exported
// customer workbook; formulas are read through their cached value.
func parseCustomerImportXLSX(data []byte) ([]string, []map[string]string, error) {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, fmt.Errorf("XLSX 文件损坏: %w", err)
	}
	files := make(map[string]*zip.File, len(reader.File))
	sheetNames := make([]string, 0, 1)
	for _, file := range reader.File {
		files[file.Name] = file
		if strings.HasPrefix(file.Name, "xl/worksheets/sheet") && strings.HasSuffix(file.Name, ".xml") {
			sheetNames = append(sheetNames, file.Name)
		}
	}
	if len(sheetNames) == 0 {
		return nil, nil, fmt.Errorf("XLSX 文件没有工作表")
	}
	// The generated file names are zero padded (sheet1.xml ... sheet10.xml), so a
	// lexical sort keeps the first sheet first.
	sortStrings(sheetNames)

	shared, err := readXLSXSharedStrings(files)
	if err != nil {
		return nil, nil, err
	}
	table, err := readXLSXSheet(files[sheetNames[0]], shared)
	if err != nil {
		return nil, nil, err
	}
	return recordsToTable(table)
}

func readXLSXSharedStrings(files map[string]*zip.File) ([]string, error) {
	file, ok := files["xl/sharedStrings.xml"]
	if !ok {
		return nil, nil
	}
	stream, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("读取 XLSX 共享字符串失败: %w", err)
	}
	defer stream.Close()

	decoder := xml.NewDecoder(stream)
	shared := make([]string, 0, 64)
	var current strings.Builder
	inItem, inText := false, false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("解析 XLSX 共享字符串失败: %w", err)
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "si":
				inItem, current = true, strings.Builder{}
			case "t":
				inText = inItem
			}
		case xml.CharData:
			if inText {
				current.Write([]byte(element))
			}
		case xml.EndElement:
			switch element.Name.Local {
			case "t":
				inText = false
			case "si":
				shared = append(shared, current.String())
				inItem = false
			}
		}
	}
	return shared, nil
}

func readXLSXSheet(file *zip.File, shared []string) ([][]string, error) {
	if file == nil {
		return nil, fmt.Errorf("XLSX 工作表缺失")
	}
	stream, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("读取 XLSX 工作表失败: %w", err)
	}
	defer stream.Close()

	decoder := xml.NewDecoder(stream)
	table := make([][]string, 0, 256)
	rowIndex := -1
	colIndex := -1
	cellType := ""
	cellRef := ""
	var cellText strings.Builder
	inValue, inInline := false, false
	var row []string

	ensureRow := func() {
		if rowIndex < 0 {
			return
		}
		for len(table) <= rowIndex {
			table = append(table, nil)
		}
		if row == nil {
			row = make([]string, 0, 32)
		}
		for len(row) <= colIndex {
			row = append(row, "")
		}
	}
	flushCell := func() {
		if rowIndex < 0 || colIndex < 0 {
			return
		}
		ensureRow()
		value := cellText.String()
		if cellType == "s" {
			if index, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && index >= 0 && index < len(shared) {
				value = shared[index]
			}
		}
		row[colIndex] = strings.TrimSpace(value)
		cellText.Reset()
		cellType, cellRef = "", ""
	}

	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("解析 XLSX 工作表失败: %w", err)
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "row":
				rowIndex++
				colIndex = -1
				row = nil
			case "c":
				cellRef, cellType, cellText = "", "", strings.Builder{}
				for _, attr := range element.Attr {
					switch attr.Name.Local {
					case "r":
						cellRef = attr.Value
					case "t":
						cellType = attr.Value
					}
				}
				colIndex = xlsxColumnIndex(cellRef, colIndex+1)
				ensureRow()
			case "v":
				inValue = true
			case "is":
				inInline = true
			case "t":
				if inInline {
					inValue = true
				}
			}
		case xml.CharData:
			if inValue {
				cellText.Write([]byte(element))
			}
		case xml.EndElement:
			switch element.Name.Local {
			case "v":
				inValue = false
			case "t":
				inValue = false
			case "is":
				inInline = false
			case "c":
				flushCell()
			case "row":
				if row != nil {
					table[rowIndex] = row
				}
			}
		}
	}
	if len(table) > customerImportMaxRows+1 {
		return nil, fmt.Errorf("数据超过 %d 行，请拆分文件后再导入", customerImportMaxRows)
	}
	return table, nil
}

// xlsxColumnIndex converts a cell reference such as "AB12" into a zero based
// column index. A missing reference falls back to the previous column + 1.
func xlsxColumnIndex(ref string, fallback int) int {
	letters := 0
	index := 0
	for _, char := range ref {
		if char < 'A' || char > 'Z' {
			break
		}
		index = index*26 + int(char-'A'+1)
		letters++
	}
	if letters == 0 {
		return fallback
	}
	return index - 1
}

// sortStrings is a tiny insertion sort; the sheet list is at most a few entries
// and avoids importing sort only for this.
func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

// autoMapCustomerHeaders matches the file headers to the target fields.
func autoMapCustomerHeaders(headers []string) map[string]string {
	mapping := make(map[string]string, len(headers))
	used := make(map[string]bool, len(headers))
	for _, header := range headers {
		normalized := normalizeHeaderName(header)
		for _, field := range CustomerImportFields {
			if used[field.Key] {
				continue
			}
			matched := false
			for _, alias := range field.Aliases {
				if normalized == normalizeHeaderName(alias) || strings.Contains(normalized, normalizeHeaderName(alias)) {
					matched = true
					break
				}
			}
			if matched {
				mapping[header] = field.Key
				used[field.Key] = true
				break
			}
		}
	}
	return mapping
}

// normalizeHeaderName removes decorations such as "（禁用）" and spaces so
// "客户级别（禁用）" still matches "客户级别".
func normalizeHeaderName(name string) string {
	name = strings.TrimSpace(strings.ToLower(name))
	if index := strings.IndexAny(name, "（("); index >= 0 {
		name = name[:index]
	}
	name = strings.NewReplacer(" ", "", "\t", "", "_", "", "-", "").Replace(name)
	return strings.TrimSpace(name)
}
