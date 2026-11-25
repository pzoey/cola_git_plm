// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"

	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func redirectProjectStages(ctx *context.Context) {
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/project-stages")
}

func renderProjectStages(ctx *context.Context) {
	items, err := odm_service.ListProjectStageAdminItems(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "机会点阶段配置"
	ctx.Data["PageIsAdminODMProjectStages"] = true
	ctx.Data["ProjectStages"] = items
	ctx.Data["StageFields"] = odm_service.ProjectStageFieldCatalog()
	ctx.Data["NumberOperators"] = []struct{ Value, Label string }{
		{odm_service.StageOpEQ, "等于"},
		{odm_service.StageOpNE, "不等于"},
		{odm_service.StageOpGT, "大于"},
		{odm_service.StageOpGTE, "大于等于"},
		{odm_service.StageOpLT, "小于"},
		{odm_service.StageOpLTE, "小于等于"},
	}
	ctx.HTML(http.StatusOK, templates.TplName("admin/odm/project_stages"))
}

func ProjectStages(ctx *context.Context) {
	renderProjectStages(ctx)
}

func ProjectStageSave(ctx *context.Context) {
	if err := odm_service.SaveProjectStageConfig(ctx, ctx.FormInt64("id"), ctx.FormTrim("code"), ctx.FormTrim("name"), ctx.FormTrim("description"), ctx.FormTrim("status"), ctx.FormInt("sort_order")); err != nil {
		ctx.Flash.Error(err.Error())
	} else if ctx.FormInt64("id") <= 0 {
		ctx.Flash.Success("机会点阶段已新增")
	} else {
		ctx.Flash.Success("机会点阶段已保存")
	}
	redirectProjectStages(ctx)
}

func ProjectStageDelete(ctx *context.Context) {
	if err := odm_service.DeleteProjectStageConfig(ctx, ctx.PathParamInt64("id")); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("机会点阶段已删除")
	}
	redirectProjectStages(ctx)
}

func ProjectStageConditionCreate(ctx *context.Context) {
	if err := odm_service.AddProjectStageCondition(ctx, ctx.PathParamInt64("id"), ctx.FormTrim("field_key"), ctx.FormTrim("operator"), ctx.FormTrim("value")); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("达标条件已添加")
	}
	redirectProjectStages(ctx)
}

func ProjectStageConditionDelete(ctx *context.Context) {
	if err := odm_service.RemoveProjectStageCondition(ctx, ctx.PathParamInt64("id"), ctx.PathParamInt64("condition_id")); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("达标条件已删除")
	}
	redirectProjectStages(ctx)
}

func ProjectStageFieldCreate(ctx *context.Context) {
	if err := odm_service.AddProjectStageAdvanceField(ctx, ctx.PathParamInt64("id"), ctx.FormTrim("field_key"), ctx.FormTrim("help_text"), ctx.FormBool("required"), ctx.FormInt("sort_order")); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("推进填写项已添加")
	}
	redirectProjectStages(ctx)
}

func ProjectStageFieldDelete(ctx *context.Context) {
	if err := odm_service.RemoveProjectStageAdvanceField(ctx, ctx.PathParamInt64("id"), ctx.PathParamInt64("field_id")); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("推进填写项已删除")
	}
	redirectProjectStages(ctx)
}
