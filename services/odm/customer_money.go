// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// YuanToFen converts an amount typed in 元 into the stored 分 value. The forms
// show 元 because users read money that way; the database keeps 分 like
// odm_project.target_amount_fen.
func YuanToFen(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	cleaned := strings.NewReplacer(",", "", "，", "", " ", "", "¥", "", "￥", "", "元", "").Replace(raw)
	value, err := strconv.ParseFloat(cleaned, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("「%s」不是有效金额", raw)
	}
	if value < 0 {
		return 0, fmt.Errorf("金额不能为负数")
	}
	fen := math.Round(value * 100)
	if fen > math.MaxInt64/2 {
		return 0, fmt.Errorf("金额超出范围")
	}
	return int64(fen), nil
}

// FenToYuan renders a stored amount for an input field without trailing zeros
// and without grouping separators, so the value round-trips through YuanToFen.
func FenToYuan(fen int64) string {
	if fen == 0 {
		return ""
	}
	negative := fen < 0
	if negative {
		fen = -fen
	}
	text := fmt.Sprintf("%d.%02d", fen/100, fen%100)
	text = strings.TrimRight(text, "0")
	text = strings.TrimSuffix(text, ".")
	if negative {
		return "-" + text
	}
	return text
}
