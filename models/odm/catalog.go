// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import "strings"

// Shared product categories used by opportunities, leads and requirements.
// An opportunity records the product classes it manages; a lead follows one
// concrete product and may also store a single category.
var ProductCategories = []string{"唇部", "面部", "眼部", "护肤", "香氛", "套装"}

var BrandPositionings = []string{"大众", "中端", "高端", "奢华"}

var CooperationModes = []string{"OEM", "ODM", "OBM"}

func IsValidProductCategory(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return true
	}
	for _, item := range ProductCategories {
		if item == value {
			return true
		}
	}
	return false
}

func IsValidBrandPositioning(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return true
	}
	for _, item := range BrandPositionings {
		if item == value {
			return true
		}
	}
	return false
}

func IsValidCooperationMode(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return true
	}
	for _, item := range CooperationModes {
		if item == value {
			return true
		}
	}
	return false
}

func NormalizeProductCategories(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] || !IsValidProductCategory(value) {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// JoinProductCategories stores normalized categories in one VARCHAR field.
func JoinProductCategories(values []string) string {
	return strings.Join(NormalizeProductCategories(values), ",")
}

// SplitProductCategories reads categories saved by JoinProductCategories.
func SplitProductCategories(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return NormalizeProductCategories(strings.Split(raw, ","))
}
