// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"strings"
	"testing"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/require"
)

func TestTaskWorkspaceHistoryVisibilityAndDrafts(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	task := newWorkTask(env, "任务关联变更")
	task.TaskCode = "HISTORY-1"
	_, err := db.GetEngine(ctx).Insert(task)
	require.NoError(t, err)
	// Task permission is checked independently of product version membership.
	_, err = TaskWorkspaceHistory(ctx, env.User2, task.ID)
	require.Error(t, err)
	_, err = TaskWorkspaceHistory(ctx, nil, task.ID)
	require.Error(t, err)
	addTaskAssigneeToProjectFixture(t, env)
	secondProject := insertTestProject(t, "PJ-SECOND-HISTORY", "第二个机会点", env.Doer.ID)
	bindApprovedProductFixture(t, secondProject, env.Product2.ID)
	team := new(odm_model.ProjectTeam)
	ok, err := db.GetEngine(ctx).Where("project_id = ?", secondProject.ID).Get(team)
	require.NoError(t, err)
	require.True(t, ok)
	_, err = db.GetEngine(ctx).Insert(&odm_model.ProjectTeamMember{
		ProjectTeamID: team.ID, UserID: env.User2.ID, TeamRole: "member",
	})
	require.NoError(t, err)
	visible := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	otherVersion := insertConcurrencyWorkspace(t, env, env.Version2.ID, env.Doer.ID, false)
	otherVersion.ProductID = env.Product2.ID
	otherVersion.TaskID = task.ID
	otherVersion.CommitMessage = "另一版本进行中"
	_, err = db.GetEngine(ctx).ID(otherVersion.ID).Cols("product_id", "task_id", "commit_message").Update(otherVersion)
	require.NoError(t, err)
	completed := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	completed.TaskID, completed.Status, completed.CommitSHA = task.ID, "completed", strings.Repeat("a", 40)
	_, err = db.GetEngine(ctx).ID(completed.ID).Cols("task_id", "status", "commit_sha").Update(completed)
	require.NoError(t, err)
	visible.TaskID, visible.CreatedAt = task.ID, time.Now().Add(-time.Hour)
	_, err = db.GetEngine(ctx).ID(visible.ID).Cols("task_id", "created_at").Update(visible)
	require.NoError(t, err)
	// An unlinked workspace in the same version must not appear.
	insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	history, err := TaskWorkspaceHistory(ctx, env.User2, task.ID)
	require.NoError(t, err)
	require.Len(t, history, 3)
	require.Equal(t, completed.ID, history[0].Workspace.ID)
	require.Equal(t, visible.ID, history[2].Workspace.ID)
	require.Empty(t, history[2].Workspace.CommitSHA)
	require.Equal(t, "暂存", history[2].StatusLabel)
	require.Equal(t, env.Version2.VersionName, history[1].VersionLabel)
	_, err = db.GetEngine(ctx).Where("project_team_id = ? AND user_id = ?", team.ID, env.User2.ID).Delete(new(odm_model.ProjectTeamMember))
	require.NoError(t, err)
	history, err = TaskWorkspaceHistory(ctx, env.User2, task.ID)
	require.NoError(t, err)
	require.Len(t, history, 2, "project visibility must not expose engineering data from a different opportunity")
	for _, item := range history {
		require.Equal(t, env.Version.ID, item.Workspace.ProductVersionID)
	}
}

// A task without an opportunity (project_id = 0, T04) must not turn the
// workspace history into a server error; it uses the task data scope.
func TestTaskWorkspaceHistoryWithoutProject(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	task := newWorkTask(env, "无机会点任务")
	task.TaskCode = "HISTORY-NOPROJECT"
	task.ProjectID = 0
	_, err := db.GetEngine(ctx).Insert(task)
	require.NoError(t, err)

	_, err = TaskWorkspaceHistory(ctx, nil, task.ID)
	require.ErrorIs(t, err, ErrDataScopeDenied)

	history, err := TaskWorkspaceHistory(ctx, env.Doer, task.ID)
	if err != nil {
		require.ErrorIs(t, err, ErrDataScopeDenied)
	} else {
		require.Empty(t, history)
	}
}
