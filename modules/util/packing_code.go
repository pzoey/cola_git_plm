// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package util

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"unicode"
)

// PackingProductCodeKey ignores scanner padding at the boundaries only.
// Keep the original payload for traceability, including case and internal separators.
func PackingProductCodeKey(code string) (normalized, hash string) {
	normalized = strings.Trim(code, " \t\r\n\ufeff")
	if normalized != "" {
		hash = fmt.Sprintf("%x", sha256.Sum256([]byte(normalized)))
	}
	return normalized, hash
}

// PackingCodeKey normalizes scanner padding for every packing code while
// preserving printable characters, case and embedded record separators.
func PackingCodeKey(code string) (normalized, hash string) {
	normalized = strings.TrimFunc(strings.Map(func(r rune) rune {
		if r == '\u200b' || r == '\ufeff' {
			return -1
		}
		return r
	}, code), unicode.IsSpace)
	return normalized, fmt.Sprintf("%x", sha256.Sum256([]byte(normalized)))
}

// PackingCodeDisplay renders GS (ASCII 29) visibly on clients that replace
// control characters with question marks. It is never used for persistence or matching.
func PackingCodeDisplay(code string) string {
	return strings.ReplaceAll(code, "\x1d", "[GS]")
}
