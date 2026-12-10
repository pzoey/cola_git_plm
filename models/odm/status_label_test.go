// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

var asciiLetters = regexp.MustCompile(`[A-Za-z]`)

// Every status that lists, filters and detail pages show must read in Chinese,
// never as its English id, and one status has one wording.
func TestStatusLabelsAreChinese(t *testing.T) {
	groups := map[string]struct {
		label    func(string) string
		statuses []string
	}{
		"enabled":     {EnabledStatusLabel, []string{"enabled", "disabled"}},
		"requirement": {RequirementStatusLabel, []string{RequirementStatusOpen, RequirementStatusActive, RequirementStatusClosed}},
		"task": {ProjectTaskStatusLabel, []string{
			ProjectTaskStatusPlanned, ProjectTaskStatusPending, ProjectTaskStatusInProgress,
			ProjectTaskStatusCompleted, ProjectTaskStatusRejected, ProjectTaskStatusCancelled,
		}},
		"project": {ProjectStatusLabel, []string{
			ProjectStatusPendingFollowup, ProjectStatusNotStarted, ProjectStatusInProgress,
			ProjectStatusCompleted, ProjectStatusCancelled,
		}},
		"product": {ProductStatusLabel, []string{
			ProductStatusPlanning, "development", "published", "discontinued",
			ProductVersionStatusDraft, ProductVersionStatusDiscussing, ProductVersionStatusConfirmed,
		}},
	}
	for name, group := range groups {
		seen := map[string]string{}
		for _, status := range group.statuses {
			label := group.label(status)
			require.NotEmpty(t, label, "%s/%s", name, status)
			require.False(t, asciiLetters.MatchString(label), "%s/%s shows %q", name, status, label)
			require.NotContains(t, seen, label, "%s: %s and %s share the label %q", name, status, seen[label], label)
			seen[label] = status
		}
	}
	require.Equal(t, "待跟进", RequirementStatusLabel(RequirementStatusOpen))
	require.Equal(t, "处理中", RequirementStatusLabel(RequirementStatusActive))
	require.Equal(t, "已停用", ProductStatusLabel("discontinued"))
	require.Equal(t, ProductStatusLabel("published"), (&Product{ProductStatus: "published"}).StatusLabel())
}
