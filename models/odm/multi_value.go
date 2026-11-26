// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"strings"

	"xorm.io/builder"
)

// MultiValueSeparator delimits a multi-select stored in one VARCHAR column.
// The serialized value always starts and ends with the separator, e.g.
// "|skincare|fragrance|", so a single key is queryable with LIKE '%|key|%'
// and "|skin|" never matches "|skincare|".
const MultiValueSeparator = "|"

// NormalizeMultiValue turns user input ("a, b、c") or an already serialized
// value into the canonical "|a|b|c|" form, dropping duplicates and blanks.
func NormalizeMultiValue(raw string) string {
	parts := SplitMultiValue(raw)
	if len(parts) == 0 {
		return ""
	}
	return MultiValueSeparator + strings.Join(parts, MultiValueSeparator) + MultiValueSeparator
}

// SplitMultiValue returns the selected keys of a serialized multi-select value,
// accepting comma / semicolon / ideographic separator / vertical bar input.
func SplitMultiValue(raw string) []string {
	normalized := strings.NewReplacer("|", ",", "，", ",", "、", ",", "；", ",", ";", ",").Replace(raw)
	seen := make(map[string]struct{})
	parts := make([]string, 0, 4)
	for _, part := range strings.Split(normalized, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if _, ok := seen[part]; ok {
			continue
		}
		seen[part] = struct{}{}
		parts = append(parts, part)
	}
	return parts
}

// MultiValueLookupCondition matches rows whose multi-select column contains key.
func MultiValueLookupCondition(column, key string) builder.Cond {
	return builder.Expr(column+" LIKE ?", "%"+MultiValueSeparator+strings.TrimSpace(key)+MultiValueSeparator+"%")
}

// MultiValueContains reports whether key is selected in a serialized
// multi-select value, so forms can pre-check their options.
func MultiValueContains(raw, key string) bool {
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	for _, part := range SplitMultiValue(raw) {
		if part == key {
			return true
		}
	}
	return false
}

// MultiValueDisplay renders selected keys with their dictionary labels.
func MultiValueDisplay(names map[string]string, raw string) string {
	parts := SplitMultiValue(raw)
	labels := make([]string, 0, len(parts))
	for _, part := range parts {
		labels = append(labels, DictItemDisplay(names, part))
	}
	return strings.Join(labels, "、")
}
