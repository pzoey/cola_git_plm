// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import "testing"

func TestRequirementTypeSelectionAllowed(t *testing.T) {
	cases := []struct {
		name, previous, status string
		found, want bool
	}{
		{"新品开发", "", "enabled", true, true},
		{"新品开发", "", "disabled", true, false},
		{"新品开发", "新品开发", "disabled", true, true},
		{"旧分类", "旧分类", "", false, true},
		{"旧分类", "", "", false, false},
		{"旧分类", "其他", "", false, false},
		{"", "", "enabled", true, false},
	}
	for _, tc := range cases {
		if got := requirementTypeSelectionAllowed(tc.name, tc.previous, tc.found, tc.status); got != tc.want {
			t.Errorf("type=%q previous=%q status=%q found=%v: got %v want %v", tc.name, tc.previous, tc.status, tc.found, got, tc.want)
		}
	}
}
