// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"encoding/json"
	"net/url"
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/require"
)

func TestTaskExecutionTargetDefinition(t *testing.T) {
	ctx := t.Context()
	catalog := &FieldCatalog{ObjectType: odm_model.SchemaObjectRequirement}
	item := &ProcessItem{
		Title:              "确认客户目标",
		Target:             &ProcessTaskTarget{Object: "lead", Action: TaskActionLeadFollowup},
		CompleteTaskFields: []*ProcessFieldRef{{Key: "result_text"}},
	}
	require.Empty(t, normalizeProcessItem(ctx, catalog, item, "行动项"))
	require.Zero(t, item.TaskTypeID)
	require.Equal(t, "requirement.lead", item.Target.Source)
	require.Equal(t, FieldSourceCommon, item.CompleteTaskFields[0].Source)
	_, err := normalizeProcessTaskTarget(&ProcessTaskTarget{Object: "product", Action: TaskActionLeadFollowup})
	require.Error(t, err)
	_, err = normalizeProcessTaskTarget(&ProcessTaskTarget{Object: "lead", Source: "arbitrary_source"})
	require.Error(t, err)
}

func TestWorkItemTaskExecutionWritesOnlySelectedTask(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	customer := &odm_model.Customer{CustomerCode: "T04-EXEC-C", CustomerName: "T04 测试", Status: "enabled"}
	require.NoError(t, odm_model.CreateCustomer(ctx, customer))
	leadID := insertTestOwnerLead(t, customer.ID, env.Doer.ID)
	req := insertTestLegacyRequirement(t, customer.ID, 0, env.Doer.ID, "T04-EXEC-REQ")
	require.NoError(t, odm_model.InsertRequirementLead(ctx, req.ID, leadID, env.Doer.ID))
	config, err := json.Marshal(&ProcessTaskConfig{Target: &ProcessTaskTarget{Object: "lead", Action: TaskActionLeadFollowup}})
	require.NoError(t, err)
	task := &odm_model.ProjectTask{
		TaskCode: "T04-EXEC-1", TaskTitle: "确认客户目标", RequirementID: req.ID, AssigneeID: env.Doer.ID,
		TaskType: odm_model.ProjectTaskTypeWork, IsApproved: true, TaskStatus: odm_model.ProjectTaskStatusPending,
		ExecutionObject: "lead", ExecutionID: leadID, ProcessConfigJSON: string(config), InitiatorID: env.Doer.ID,
	}
	sibling := *task
	sibling.TaskCode, sibling.TaskTitle = "T04-EXEC-2", "核对交付范围"
	otherObject := *sibling
	otherObject.TaskCode, otherObject.ExecutionObject = "T04-EXEC-3", "requirement"
	for _, row := range []*odm_model.ProjectTask{task, &sibling, &otherObject} {
		_, err := db.GetEngine(ctx).Insert(row)
		require.NoError(t, err)
	}
	ref := TaskExecutionRef{Object: "lead", ID: leadID}
	rows, err := ListBusinessExecutionTasks(ctx, env.Doer, ref, ref)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Error(t, CompleteProjectTaskBy(ctx, env.Doer, task.ID), "不能跳过已配置的业务动作")
	require.Error(t, CompleteTaskExecution(ctx, env.Doer, task.ID, url.Values{}))
	require.NoError(t, CompleteTaskExecution(ctx, env.Doer, task.ID, url.Values{"content": {"客户确认优先展示色号"}}))
	saved, err := GetProjectTaskByID(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, odm_model.ProjectTaskStatusCompleted, saved.TaskStatus)
	require.Equal(t, "客户确认优先展示色号", saved.ResultText)
	other, err := GetProjectTaskByID(ctx, sibling.ID)
	require.NoError(t, err)
	require.Equal(t, odm_model.ProjectTaskStatusPending, other.TaskStatus)
	_, count, err := odm_model.ListLeadFollowups(ctx, leadID, 1, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
}
