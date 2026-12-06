// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/xuri/excelize/v2"
)

type aiFormSourceRow struct {
	Number int `json:"line"`
	Cells []string `json:"cells"`
}

type AIFormStructuredSource struct {
	Header []string `json:"header"`
	Rows []aiFormSourceRow `json:"source_rows"`
}

// AIFormBatchSource preserves explicit source rows for spreadsheets and
// delimited files. A Word document or prose has no reliable row boundary.
func AIFormBatchSource(name string, r io.Reader) (string, *AIFormStructuredSource, error) {
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".xlsx" && ext != ".csv" && ext != ".tsv" {
		content, err := AIFormSource(name, r)
		return content, nil, err
	}
	data, err := io.ReadAll(io.LimitReader(r, AIFormFileLimit+1))
	if err != nil || len(data) > AIFormFileLimit {
		return "", nil, errors.New("文件读取失败或超过 5 MB")
	}
	source := new(AIFormStructuredSource)
	bytesSeen := 0
	add := func(line int, cells []string) error {
		if len(cells) > 100 {
			return errors.New("资料的列数超过 100，请移除无关列")
		}
		nonEmpty := false
		for _, value := range cells {
			if strings.TrimSpace(value) != "" { nonEmpty = true }
			bytesSeen += len(value)+1
		}
		if bytesSeen > aiSourceLimit {
			return errors.New("表格内容过多，请拆分")
		}
		if !nonEmpty { return nil }
		if source.Header == nil {
			source.Header = cells
			return nil
		}
		if len(source.Rows) >= aiBatchLimit {
			return fmt.Errorf("源文件超过 %d 条数据行，请拆分后再用 AI 整理", aiBatchLimit)
		}
		source.Rows = append(source.Rows, aiFormSourceRow{Number:line, Cells:cells})
		return nil
	}
	switch ext {
	case ".xlsx":
		f, err := excelize.OpenReader(bytes.NewReader(data), excelize.Options{UnzipSizeLimit:16<<20, UnzipXMLSizeLimit:8<<20})
		if err != nil { return "", nil, errors.New("无法读取 Excel 文件") }
		defer f.Close()
		sheets := f.GetSheetList()
		if len(sheets)==0 { return "", nil, errors.New("Excel 中没有工作表") }
		rows, err := f.Rows(sheets[0])
		if err != nil { return "", nil, errors.New("无法读取第一个工作表") }
		defer rows.Close()
		for line:=1; rows.Next(); line++ {
			if line>200 { return "", nil, errors.New("首个工作表超过 200 行，请拆分后再清洗") }
			cells, err := rows.Columns()
			if err != nil { return "", nil, errors.New("读取 Excel 行失败") }
			if err := add(line, cells); err != nil { return "", nil, err }
		}
		if rows.Error()!=nil { return "", nil, errors.New("读取 Excel 工作表失败") }
	case ".csv", ".tsv":
		if !utf8.Valid(data) { return "",nil,errors.New("请上传 UTF-8 表格文本") }
		c := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(data),"\ufeff")))
		c.FieldsPerRecord = -1
		if ext == ".tsv" { c.Comma = '\t' }
		for {
			cells, err := c.Read()
			if errors.Is(err,io.EOF) { break }
			if err != nil { return "",nil,errors.New("CSV/TSV 表格格式不正确") }
			line, _ := c.FieldPos(0)
			if err := add(line,cells); err != nil { return "",nil,err }
		}
	}
	if len(source.Rows)==0 {
		return "",nil,errors.New("请提供带表头和至少一条数据的表格")
	}
	raw,err:=json.Marshal(source)
	if err!=nil { return "",nil,err }
	return string(raw),source,nil
}

// Reconcile before permitting any import token to be signed. The generated
// workbook follows original row order, regardless of the model's output order.
func reconcileAIFormSource(draft *AIFormDraft, source *AIFormStructuredSource) error {
	if len(draft.Rows)!=len(source.Rows) {
		return fmt.Errorf("源表有 %d 条，模型只整理出 %d 条，未生成可导入草稿；请拆分或补充映射说明",len(source.Rows),len(draft.Rows))
	}
	index := make(map[string]int,len(source.Rows))
	for i,row:=range source.Rows { index[strconv.Itoa(row.Number)] = i }
	ordered := make([]map[string]string,len(source.Rows))
	for _,row:=range draft.Rows {
		rowID := strings.TrimSpace(row["_source_row"])
		i,ok := index[rowID]
		if !ok || ordered[i]!=nil { return errors.New("模型缺少有效源行号或重复映射，未生成可导入草稿") }
		delete(row,"_source_row")
		if len(row)==0 { return fmt.Errorf("源表第 %s 行无法映射，请补充对应关系后重试",rowID) }
		ordered[i]=row
	}
	draft.Rows=ordered
	draft.SourceHeader=source.Header
	for _,row:=range source.Rows { draft.SourceRows=append(draft.SourceRows,row.Number) }
	return nil
}
