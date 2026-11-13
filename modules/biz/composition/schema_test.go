// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package composition

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompositionRoundTrip(t *testing.T) {
	rows := []Row{{LineID: "L002", MaterialCode: "PKG-2", MaterialName: "管,盖", Specification: `2"`, Quantity: "001.0500", Unit: "pcs", Note: "含,逗号"}, {LineID: "L001", MaterialCode: "RAW-1", MaterialName: "膏体", Quantity: "0.00000001", Unit: "kg"}}
	data, err := Serialize(rows)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(data), Header+"L001,"))
	assert.True(t, strings.HasSuffix(string(data), "\n"))
	parsed, err := Parse(data)
	require.NoError(t, err)
	require.Len(t, parsed, 2)
	assert.Equal(t, "1.05", parsed[1].Quantity)
	assert.Equal(t, "管,盖", parsed[1].MaterialName)
	assert.Equal(t, `2"`, parsed[1].Specification)
	again, err := Serialize(parsed)
	require.NoError(t, err)
	assert.Equal(t, data, again)
	assert.Equal(t, "001.0500", rows[0].Quantity, "normalizing does not mutate caller snapshots")
	empty, err := Parse([]byte(Header))
	require.NoError(t, err)
	assert.Empty(t, empty)
	data, err = Serialize(empty)
	require.NoError(t, err)
	assert.Equal(t, Header, string(data))
}

func TestCompositionInvalid(t *testing.T) {
	valid := "L1,A,Name,Spec,1,pcs,Note\n"
	for name, data := range map[string]string{"unknown column": strings.Replace(Header, "note", "unknown", 1) + valid, "duplicate header": strings.Replace(Header, "note", "unit", 1) + valid, "missing header": valid, "BOM": "\xef\xbb\xbf" + Header + valid, "CRLF": strings.ReplaceAll(Header+valid, "\n", "\r\n"), "multiline": Header + "L1,A,\"a\nb\",,1,pcs,\n", "bad quote": Header + "L1,A,\"a,,1,pcs,\n", "invalid UTF8": Header + "L1,A,\xff,,1,pcs,\n", "too large": strings.Repeat("x", MaxBytes+1)} {
		t.Run(name, func(t *testing.T) { _, err := Parse([]byte(data)); require.ErrorIs(t, err, ErrInvalid) })
	}
	for _, quantity := range []string{"0", "0.00000000", "-1", "+1", "1e2", "NaN", "1.", ".1", "1.000000001", "1000000000000"} {
		t.Run(quantity, func(t *testing.T) {
			_, err := Parse([]byte(Header + "L1,A,Name,," + quantity + ",pcs,\n"))
			require.ErrorIs(t, err, ErrInvalid)
		})
	}
	for _, data := range []string{valid + valid, valid + "L2,A,Name,,2,pcs,\n", "L1,A,Name,,1,,\n", "L1,a,Name,,1,pcs,\n"} {
		_, err := Parse([]byte(Header + data))
		require.ErrorIs(t, err, ErrInvalid)
	}
}

func TestCompositionDiff(t *testing.T) {
	a := Row{LineID: "L1", MaterialCode: "A", MaterialName: "旧", Quantity: "1", Unit: "pcs"}
	b := a
	b.MaterialCode = "B"
	b.MaterialName = "新"
	b.Quantity = "2"
	b.Specification = "大"
	b.Unit = "kg"
	b.Note = "验证"
	changes, err := Diff([]Row{a}, []Row{b})
	require.NoError(t, err)
	require.Len(t, changes, 1)
	assert.Equal(t, "replace", changes[0].Kind)
	s := Summary(changes)
	for _, want := range []string{"[L1]", "A → B", "名称：旧 → 新", "规格： → 大", "数量：1 → 2", "单位：pcs → kg", "备注： → 验证"} {
		assert.Contains(t, s, want)
	}
	b = a
	b.Quantity = "01.000"
	changes, err = Diff([]Row{a}, []Row{b})
	require.NoError(t, err)
	assert.Empty(t, changes)
	b = a
	b.LineID = "L2"
	changes, err = Diff([]Row{a}, []Row{b})
	require.NoError(t, err)
	require.Len(t, changes, 2)
	assert.Equal(t, "remove", changes[0].Kind)
	assert.Equal(t, "add", changes[1].Kind)
}

func TestMetadataSchema(t *testing.T) {
	valid := "schemaVersion: 1\nproduct:\n  code: LIP-001\n  name: 标准口红\nbomSchemaVersion: 1\n"
	m, err := ParseMetadata([]byte(valid))
	require.NoError(t, err)
	assert.Equal(t, "标准口红", m.Product.Name)
	for _, s := range []string{valid + "unknown: true\n", valid + "---\na: 1\n", strings.Replace(valid, "bomSchemaVersion: 1", "bomSchemaVersion: 2", 1), strings.Replace(valid, "schemaVersion: 1", "schemaVersion: 2", 1)} {
		_, err := ParseMetadata([]byte(s))
		require.ErrorIs(t, err, ErrInvalid)
	}
}
