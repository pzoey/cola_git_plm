// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package admin

import (
	"net/http"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
)

func AutomationTasks(ctx *context.Context) {
	tasks, err := odm_model.GetAutomationTasks(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "自动化任务"
	ctx.Data["PageIsAdminAutomationTasks"] = true
	ctx.Data["AutomationTasks"] = tasks
	ctx.HTML(http.StatusOK, templates.TplName("admin/automation_tasks"))
}

func SaveAutomationTask(ctx *context.Context) {
	task, enabled := ctx.FormTrim("task"), ctx.FormTrim("enabled")
	switch task {
	case odm_model.AutomationMailWorkItems, odm_model.AutomationProjectReview:
	default:
		ctx.HTTPError(http.StatusBadRequest, "未知的自动化任务")
		return
	}
	if enabled != "true" && enabled != "false" {
		ctx.HTTPError(http.StatusBadRequest, "无效的开关值")
		return
	}
	if err := odm_model.SaveAutomationTask(ctx, task, enabled == "true"); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Flash.Success("自动化任务状态已保存")
	ctx.Redirect(setting.AppSubURL + "/-/admin/config/automation-tasks")
}
