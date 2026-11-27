// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func RequirementTypes(ctx *context.Context) {
	types, err := odm_model.ListRequirementTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "需求类型"
	ctx.Data["PageIsAdminODMRequirementTypes"] = true
	ctx.Data["RequirementTypes"] = types
	ctx.HTML(http.StatusOK, templates.TplName("admin/odm/requirement_types"))
}

func RequirementTypeSave(ctx *context.Context) {
	err := odm_service.SaveRequirementTypeWithCode(ctx, ctx.FormInt64("id"), ctx.FormTrim("code"), ctx.FormTrim("name"),
		ctx.FormTrim("description"), ctx.FormTrim("status"), ctx.FormInt("sort_order"))
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("需求类型已保存")
	}
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/requirement-types")
}

func RequirementFollowupTypes(ctx *context.Context) {
	types, err := odm_model.ListRequirementFollowupTypes(ctx, false)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "需求跟进类型"
	ctx.Data["PageIsAdminODMRequirementFollowupTypes"] = true
	ctx.Data["RequirementFollowupTypes"] = types
	ctx.HTML(http.StatusOK, templates.TplName("admin/odm/requirement_followup_types"))
}

func RequirementFollowupTypeSave(ctx *context.Context) {
	err := odm_service.SaveRequirementFollowupType(ctx, ctx.FormInt64("id"), ctx.FormTrim("name"),
		ctx.FormTrim("description"), ctx.FormTrim("status"), ctx.FormInt("sort_order"))
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("需求跟进类型已保存")
	}
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/requirement-followup-types")
}
