// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"testing"

	"gitea.dev/modelmigration/migrationtest"
	"github.com/stretchr/testify/require"
)

type legacyTaskV386 struct {
	ID        int64 `xorm:"pk autoincr"`
	TaskTitle string
}

func (legacyTaskV386) TableName() string { return "odm_project_task" }

type legacyProjectV386 struct {
	ID          int64 `xorm:"pk autoincr"`
	ProjectName string
}

func (legacyProjectV386) TableName() string { return "odm_project" }

func TestAddODMCoreBusinessFields(t *testing.T) {
	x, cleanup := migrationtest.PrepareTestEnv(t, 0, new(legacyTaskV386), new(legacyProjectV386))
	defer cleanup()
	if x == nil || t.Failed() {
		return
	}
	_, err := x.Insert(&legacyTaskV386{TaskTitle: "旧任务"}, &legacyProjectV386{ProjectName: "旧项目"})
	require.NoError(t, err)
	require.NoError(t, AddODMCoreBusinessFields(t.Context(), x))
	require.NoError(t, AddODMCoreBusinessFields(t.Context(), x), "migration must tolerate retry")
	rows, err := x.Query("SELECT task_title, description, work_goal, acceptance_criteria, result_text, started_at FROM odm_project_task")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "旧任务", string(rows[0]["task_title"]))
	_, err = x.Exec("UPDATE odm_project_task SET description = ?, work_goal = ?, acceptance_criteria = ? WHERE id = 1", "说明", "目标", "标准")
	require.NoError(t, err)
	_, err = x.Exec("UPDATE odm_project_task SET description = ?, work_goal = ?, acceptance_criteria = ? WHERE id = 1", "", "", "")
	require.NoError(t, err)
	rows, err = x.Query("SELECT project_name, project_type_id FROM odm_project")
	require.NoError(t, err)
	require.Equal(t, "旧项目", string(rows[0]["project_name"]))
	require.Equal(t, "0", string(rows[0]["project_type_id"]))
	_, err = x.Insert(&projectTypeV386{Name: "企业自定义分类", Status: "enabled"})
	require.NoError(t, err)
}
