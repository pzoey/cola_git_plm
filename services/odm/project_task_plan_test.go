// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func taskIDs(tasks []*odm_model.ProjectTask) []int64 {
	ids := make([]int64, 0, len(tasks))
	for _, task := range tasks {
		ids = append(ids, task.ID)
	}
	return ids
}

// TestRequirementActionItemsPlanAndRelease is the T04 acceptance scenario:
// one requirement with two manual action items; releasing one puts only that
// one into the assignee's to-do list, the other stays planned on the
// requirement.
func TestRequirementActionItemsPlanAndRelease(t *testing.T) {
	env := setupTaskTestEnv(t)
	addTaskAssigneeToProjectFixture(t, env)
	ctx := t.Context()

	first := newWorkTask(env, "行动项一")
	second := newWorkTask(env, "行动项二")
	first.WorkGoal, first.AcceptanceCriteria = "确认样品", "客户签样"
	require.NoError(t, CreateProjectTask(ctx, env.Doer, first))
	require.NoError(t, CreateProjectTask(ctx, env.Doer, second))
	assert.Equal(t, odm_model.ProjectTaskStatusPlanned, first.TaskStatus)
	assert.Equal(t, odm_model.ProjectTaskStatusPlanned, second.TaskStatus)

	todos, err := ListOpenProjectTasksByAssignee(ctx, env.User2.ID, 50)
	require.NoError(t, err)
	assert.NotContains(t, taskIDs(todos), first.ID)
	assert.NotContains(t, taskIDs(todos), second.ID)

	// A planned task may still be adjusted.
	require.NoError(t, AssignProjectTask(ctx, second.ID, env.Doer.ID))
	require.NoError(t, AssignProjectTask(ctx, second.ID, env.User2.ID))

	require.Error(t, CompleteProjectTask(ctx, first.ID), "planned tasks must be released before completion")
	require.NoError(t, ReleaseProjectTask(ctx, env.Doer, first.ID))
	require.Error(t, ReleaseProjectTask(ctx, env.Doer, first.ID), "a task is released only once")

	todos, err = ListOpenProjectTasksByAssignee(ctx, env.User2.ID, 50)
	require.NoError(t, err)
	assert.Contains(t, taskIDs(todos), first.ID)
	assert.NotContains(t, taskIDs(todos), second.ID)

	items, _, err := ListProjectTasks(ctx, ProjectTaskListOptions{UserID: env.User2.ID, Scope: "all", Status: "all", Page: 1, PageSize: 50})
	require.NoError(t, err)
	listed := map[int64]bool{}
	for _, item := range items {
		listed[item.ID] = true
	}
	assert.True(t, listed[first.ID])
	assert.False(t, listed[second.ID], "planned tasks stay out of the assignee's task list")

	released, err := GetProjectTaskByID(ctx, first.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.ProjectTaskStatusPending, released.TaskStatus)
	assert.Equal(t, env.Doer.ID, released.ReleasedBy)
	assert.False(t, released.ReleasedAt.IsZero())

	onRequirement, err := ListRequirementTasks(ctx, env.Doer, env.Requirement)
	require.NoError(t, err)
	require.Len(t, onRequirement, 2)
	for _, item := range onRequirement {
		if item.ID == second.ID {
			assert.Equal(t, odm_model.ProjectTaskStatusPlanned, item.TaskStatus)
			assert.True(t, item.CanRelease)
		} else {
			assert.False(t, item.CanRelease)
		}
	}
}

func TestReleaseProjectTaskChecksPermissionAndApproval(t *testing.T) {
	env := setupTaskTestEnv(t)
	addTaskAssigneeToProjectFixture(t, env)
	ctx := t.Context()

	task := newWorkTask(env, "需审批后下达")
	require.NoError(t, CreateProjectTask(ctx, env.Doer, task))

	// The assignee is neither the requirement owner nor the initiator.
	env.User2.IsAdmin = false
	err := ReleaseProjectTask(ctx, env.User2, task.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "需求负责人、任务发起人或管理员")

	_, err = db.GetEngine(ctx).ID(env.Requirement.ID).Cols("is_approved").Update(&odm_model.ProjectRequirement{IsApproved: false})
	require.NoError(t, err)
	err = ReleaseProjectTask(ctx, env.Doer, task.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), RequirementNotApprovedForRelease)

	saved, err := GetProjectTaskByID(ctx, task.ID)
	require.NoError(t, err)
	assert.Equal(t, odm_model.ProjectTaskStatusPlanned, saved.TaskStatus)
}

func TestProjectTaskCategoryLocked(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()

	task := newWorkTask(env, "分类锁定")
	require.NoError(t, CreateProjectTask(ctx, env.Doer, task))
	err := UpdateProjectTask(ctx, env.Doer, task.ID, UpdateProjectTaskInput{
		TaskTitle: task.TaskTitle,
		TaskType:  odm_model.ProjectTaskTypeApproval,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "任务分类创建后不可修改")

	other := insertTestTaskRequirement(t, env, "REQ-T04-2", env.Project.ID)
	err = UpdateProjectTask(ctx, env.Doer, task.ID, UpdateProjectTaskInput{
		TaskTitle:     task.TaskTitle,
		RequirementID: other.ID,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "所属需求不可更换")
}

func TestCreateProjectTaskRejectsExtWithoutSchema(t *testing.T) {
	env := setupTaskTestEnv(t)
	task := newWorkTask(env, "无 Schema 扩展字段")
	work, err := odm_model.GetTaskTypeByCode(t.Context(), odm_model.ProjectTaskTypeWork)
	require.NoError(t, err)
	err = CreateProjectTaskWithExt(t.Context(), env.Doer, task, map[string][]string{TaskExtPrefix(work.ID) + "foo": {"bar"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "没有扩展字段")
}
