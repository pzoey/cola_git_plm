// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// WorkItemTaskDefinitions reads the template that generated this work item's
// plan. Work items without a saved plan can use their category's active version.
func WorkItemTaskDefinitions(ctx context.Context, req *odm_model.ProjectRequirement) (*odm_model.RequirementProcessTemplate, *ProcessTemplateConfig, error) {
	if req == nil || req.RequirementTypeID <= 0 {
		return nil, nil, nil
	}
	instance, err := odm_model.GetRequirementProcessInstance(ctx, req.ID, processFirstRound)
	if err != nil {
		return nil, nil, err
	}
	var tpl *odm_model.RequirementProcessTemplate
	if instance != nil && instance.TemplateID > 0 {
		tpl, err = odm_model.GetRequirementProcessTemplateByID(ctx, instance.TemplateID)
	} else {
		tpl, err = odm_model.GetActiveRequirementProcessTemplate(ctx, req.RequirementTypeID)
	}
	if err != nil || tpl == nil {
		return tpl, nil, err
	}
	if !tpl.IsPublished() || tpl.RequirementTypeID != req.RequirementTypeID {
		return nil, nil, fmt.Errorf("无法读取当前工作事项的行动项版本")
	}
	cfg, err := ParseProcessTemplateConfig(tpl.ConfigJSON)
	return tpl, cfg, err
}

// AddWorkItemTask creates a supplemental task from an action definition. It
// retains the existing manual-task approval flow and still starts in planning.
func AddWorkItemTask(ctx context.Context, doer *user_model.User, requirementID int64, key string, assigneeID int64, dueDate, description string) (*odm_model.ProjectTask, error) {
	req, err := loadTaskRequirement(ctx, doer, requirementID)
	if err != nil {
		return nil, err
	}
	if !CanReadExecutionRequirement(ctx, doer, req) {
		return nil, ErrDataScopeDenied
	}
	tpl, cfg, err := WorkItemTaskDefinitions(ctx, req)
	if err != nil {
		return nil, err
	}
	if tpl == nil || cfg == nil || cfg.Item(key) == nil {
		return nil, fmt.Errorf("请选择当前工作事项配置的行动项")
	}
	item := cfg.Item(key)
	due := time.Now().AddDate(0, 0, item.DueOffsetDays).Format("2006-01-02")
	if dueDate != "" {
		due = dueDate
	}
	reqDoc, err := RequirementSchemaDocument(ctx, req)
	if err != nil {
		return nil, err
	}
	selection := &RequirementProcessSelection{Items: []*RequirementProcessItemInput{
		{Key: key, Include: true, AssigneeID: assigneeID, DueDate: due},
	}}
	resolved, err := resolveProcessItems(ctx, cfg, tpl, req, reqDoc, selection)
	if err != nil {
		return nil, err
	}
	if len(resolved) != 1 {
		return nil, fmt.Errorf("无法读取所选行动项")
	}
	selected := resolved[0]
	if err := validateProcessTeamAssignments(ctx, doer, req.ProjectID, resolved); err != nil {
		return nil, err
	}
	snapshot, err := json.Marshal(selected.Config)
	if err != nil {
		return nil, err
	}
	startAt, _ := ParseDate(selected.StartDate)
	dueAt, _ := ParseDate(selected.DueDate)
	task := &odm_model.ProjectTask{
		TaskTitle: selected.Title, Description: description, WorkGoal: selected.WorkGoal, AcceptanceCriteria: selected.AcceptanceCriteria,
		TaskTypeID: selected.TaskTypeID, RequirementID: req.ID, AssigneeID: assigneeID, StartedAt: startAt, DueAt: dueAt,
		ProcessTemplateID: tpl.ID, ProcessTemplateVersion: tpl.Version, ProcessItemKey: key, ProcessConfigJSON: string(snapshot),
	}
	if err := createProjectTask(ctx, doer, task, nil, createProjectTaskOptions{
		UseActionDefinition: true, DeferExtValidation: true, UseSchemaVersion: true, SchemaVersion: selected.Config.TaskSchemaVersion,
	}); err != nil {
		return nil, err
	}
	return task, nil
}
