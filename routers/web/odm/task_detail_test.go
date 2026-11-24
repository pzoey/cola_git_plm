// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"testing"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/services/contexttest"
	odm_service "gitea.dev/services/odm"

	"github.com/stretchr/testify/require"
)

func TestTaskDetailTabs(t *testing.T) {
	for _, tab := range []string{"", "info", "records", "workspaces", "issues", "messages", "unknown"} {
		t.Run(tab, func(t *testing.T) {
			ctx, _ := contexttest.MockContext(t, "GET /odm/tasks/12?tab="+tab)
			assignTaskPageData(ctx, &odm_service.ProjectTaskDetailData{Task: &odm_model.ProjectTask{ID: 12}})
			expected := tab
			if tab != "records" && tab != "workspaces" {
				expected = "info"
			}
			require.Equal(t, expected, ctx.Data["ActiveTab"])
			require.NotNil(t, ctx.Data["WorkspaceHistory"])
		})
	}
}
