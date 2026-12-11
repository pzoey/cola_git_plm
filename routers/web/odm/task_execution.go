// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func assignBusinessExecutionTasks(ctx *context.Context, refs ...odm_service.TaskExecutionRef) {
	rows, err := odm_service.ListBusinessExecutionTasks(ctx, ctx.Doer, refs...)
	if err != nil {
		log.Warn("Could not load ODM business task sidebar: %v", err)
		return
	}
	ctx.Data["BusinessExecutionTasks"] = rows
}

func assignTaskExecution(ctx *context.Context, detail *odm_service.ProjectTaskDetailData) {
	task := detail.Task
	cfg, _ := ctx.Data["TaskProcess"].(*odm_service.ProcessTaskConfig)
	action := odm_service.TaskExecutionAction(cfg)
	ctx.Data["TaskExecutionAction"] = action
	ctx.Data["TaskExecutionForm"] = ""
	if task.ExecutionID <= 0 {
		return
	}
	ref := odm_service.TaskExecutionRef{Object: task.ExecutionObject, ID: task.ExecutionID}
	view, err := odm_service.ReadTaskExecution(ctx, ctx.Doer, ref)
	if err != nil || view == nil {
		return
	}
	var link string
	switch view.Object {
	case "requirement":
		link = requirementPath(view.ID)
	case "lead":
		link = leadPath(view.ID)
	case "project":
		link = fmt.Sprintf("%s/odm/projects/%d", setting.AppSubURL, view.ID)
	case "product":
		link = fmt.Sprintf("%s/odm/products/%d", setting.AppSubURL, view.ID)
	case "product_version":
		link = fmt.Sprintf("%s/odm/products/%d?version_id=%d", setting.AppSubURL, view.ProductID, view.ID)
	}
	ctx.Data["TaskExecutionView"], ctx.Data["TaskExecutionURL"] = view, link
	canComplete, _ := ctx.Data["CanComplete"].(bool)
	if !canComplete || action == "" || !task.IsApproved || task.RequiresMaterialInquiry() ||
		odm_service.EnsureBusinessWritable(ctx, "project_task", task.ID) != nil ||
		odm_service.EnsureBusinessWritable(ctx, view.Object, view.ID) != nil {
		return
	}
	switch action {
	case odm_service.TaskActionLeadFollowup:
		ok, _ := odm_service.CanAddLeadFollowup(ctx, ctx.Doer, view.Lead)
		if !ok {
			return
		}
	case odm_service.TaskActionRequirementFollowup:
		if view.Requirement == nil || !hasPerm(ctx, "odm:requirement:followup-add") {
			return
		}
		types, err := odm_model.ListRequirementFollowupTypes(ctx, true)
		if err != nil {
			return
		}
		ctx.Data["TaskExecutionFollowupTypes"] = types
	default:
		return
	}
	ctx.Data["TaskExecutionForm"] = action
}
