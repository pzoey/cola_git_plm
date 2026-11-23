// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	odm_model "gitea.dev/models/odm"
)

// normalizeProductAttribute is shared by product, version and material forms.
func normalizeProductAttribute(attribute *odm_model.Attribute, raw string) (any, bool, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, true, nil
	}
	value, empty, err := normalizeProductAttributeValue(attribute, raw)
	if err != nil || empty {
		return value, empty, err
	}
	if number, ok := value.(float64); ok && (math.IsNaN(number) || math.IsInf(number, 0)) {
		return nil, false, fmt.Errorf("必须为有限数字")
	}
	if attribute.ValidationJSON == "" {
		return value, false, nil
	}
	var rules AttributeValidation
	if err := json.Unmarshal([]byte(attribute.ValidationJSON), &rules); err != nil {
		return nil, false, fmt.Errorf("属性校验配置无效")
	}
	if text, ok := value.(string); ok {
		size := utf8.RuneCountInString(text)
		if size < rules.MinLength || (rules.MaxLength > 0 && size > rules.MaxLength) {
			return nil, false, fmt.Errorf("文本长度不符合属性配置")
		}
	}
	if number, ok := value.(float64); ok {
		if rules.MinValue != "" {
			min, err := strconv.ParseFloat(rules.MinValue, 64)
			if err != nil || math.IsNaN(min) || math.IsInf(min, 0) {
				return nil, false, fmt.Errorf("最小值配置无效")
			}
			if number < min {
				return nil, false, fmt.Errorf("小于配置的最小值")
			}
		}
		if rules.MaxValue != "" {
			max, err := strconv.ParseFloat(rules.MaxValue, 64)
			if err != nil || math.IsNaN(max) || math.IsInf(max, 0) {
				return nil, false, fmt.Errorf("最大值配置无效")
			}
			if number > max {
				return nil, false, fmt.Errorf("大于配置的最大值")
			}
		}
		if rules.DecimalPlaces > 0 {
			factor := math.Pow10(rules.DecimalPlaces)
			if math.Abs(number*factor-math.Round(number*factor)) > 1e-7 {
				return nil, false, fmt.Errorf("小数位数超过属性配置")
			}
		}
	}
	return value, false, nil
}
