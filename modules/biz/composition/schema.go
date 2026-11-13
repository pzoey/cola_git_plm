// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package composition

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v4"
)

const (
	SchemaVersion = 1
	MaxBytes      = 1024 * 1024
	MaxRows       = 10000
	Header        = "line_id,material_code,material_name,specification,quantity,unit,note\n"
)

var (
	ErrInvalid      = errors.New("invalid composition")
	linePattern     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	codePattern     = regexp.MustCompile(`^[A-Z0-9][A-Z0-9._-]{0,63}$`)
	quantityPattern = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,8})?$`)
)

type Row struct {
	LineID        string `json:"line_id"`
	MaterialCode  string `json:"material_code"`
	MaterialName  string `json:"material_name"`
	Specification string `json:"specification"`
	Quantity      string `json:"quantity"`
	Unit          string `json:"unit"`
	Note          string `json:"note"`
}

type Metadata struct {
	SchemaVersion int `yaml:"schemaVersion"`
	Product       struct {
		Code string `yaml:"code"`
		Name string `yaml:"name"`
	} `yaml:"product"`
	BOMSchemaVersion int `yaml:"bomSchemaVersion"`
}

func ParseMetadata(data []byte) (Metadata, error) {
	var m Metadata
	if len(data) > 16*1024 || !utf8.Valid(data) {
		return m, ErrInvalid
	}
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	if err := d.Decode(&m); err != nil {
		return m, fmt.Errorf("ParseMetadata: %w: %v", ErrInvalid, err)
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return m, fmt.Errorf("ParseMetadata: %w: expected one document", ErrInvalid)
	}
	if m.SchemaVersion != SchemaVersion || m.BOMSchemaVersion != SchemaVersion || !codePattern.MatchString(m.Product.Code) || m.Product.Name == "" || !validText(m.Product.Name, 255) {
		return m, ErrInvalid
	}
	return m, nil
}

func Parse(data []byte) ([]Row, error) {
	if len(data) > MaxBytes || !utf8.Valid(data) || bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) || bytes.ContainsRune(data, '\r') {
		return nil, ErrInvalid
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = 7
	head, err := r.Read()
	if err != nil || !slices.Equal(head, strings.Split(strings.TrimSuffix(Header, "\n"), ",")) {
		return nil, fmt.Errorf("Parse: %w: expected fixed CSV header", ErrInvalid)
	}
	rows := make([]Row, 0)
	for {
		fields, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("Parse: %w: %v", ErrInvalid, err)
		}
		if len(rows) >= MaxRows {
			return nil, fmt.Errorf("Parse: %w: too many rows", ErrInvalid)
		}
		rows = append(rows, Row{LineID: fields[0], MaterialCode: fields[1], MaterialName: fields[2], Specification: fields[3], Quantity: fields[4], Unit: fields[5], Note: fields[6]})
	}
	return Normalize(rows)
}

func validText(s string, limit int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && !strings.ContainsFunc(s, unicode.IsControl)
}

func Normalize(rows []Row) ([]Row, error) {
	if len(rows) > MaxRows {
		return nil, ErrInvalid
	}
	result := slices.Clone(rows)
	ids, codes := map[string]bool{}, map[string]bool{}
	for i := range result {
		r := &result[i]
		if !linePattern.MatchString(r.LineID) || !codePattern.MatchString(r.MaterialCode) || ids[r.LineID] || codes[r.MaterialCode] || strings.TrimSpace(r.MaterialName) == "" || strings.TrimSpace(r.Unit) == "" || !validText(r.MaterialName, 255) || !validText(r.Specification, 255) || !validText(r.Unit, 32) || !validText(r.Note, 2048) || !quantityPattern.MatchString(r.Quantity) {
			return nil, fmt.Errorf("Normalize: %w: row %d", ErrInvalid, i+1)
		}
		parts := strings.SplitN(r.Quantity, ".", 2)
		integer := strings.TrimLeft(parts[0], "0")
		if integer == "" {
			integer = "0"
		}
		fraction := ""
		if len(parts) == 2 {
			fraction = strings.TrimRight(parts[1], "0")
		}
		if integer == "0" && fraction == "" {
			return nil, fmt.Errorf("Normalize: %w: quantity must be positive", ErrInvalid)
		}
		r.Quantity = integer
		if fraction != "" {
			r.Quantity += "." + fraction
		}
		ids[r.LineID], codes[r.MaterialCode] = true, true
	}
	slices.SortFunc(result, func(a, b Row) int { return strings.Compare(a.LineID, b.LineID) })
	return result, nil
}

func Serialize(rows []Row) ([]byte, error) {
	rows, err := Normalize(rows)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString(Header)
	w := csv.NewWriter(&buf)
	for _, r := range rows {
		if err := w.Write([]string{r.LineID, r.MaterialCode, r.MaterialName, r.Specification, r.Quantity, r.Unit, r.Note}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	if buf.Len() > MaxBytes {
		return nil, ErrInvalid
	}
	return buf.Bytes(), nil
}
