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
	renderRequirementTypes(ctx)
}

func renderRequirementTypes(ctx *context.Context) {
	types, err := odm_model.ListRequirementTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "工作事项类型"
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
		ctx.Flash.Success("工作事项类型已保存")
	}
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/requirement-types")
}

// meiyuanInitView is the result list shown after installing the Meiyuan V1
// requirement configuration.
type meiyuanInitView struct {
	Inserted  []string
	Skipped   []string
	Conflicts []string
	Failed    []string
}

// RequirementTypeInitMeiyuanV1 installs the missing parts of the Meiyuan V1
// requirement configuration. Existing rows are never changed. The result is
// rendered on the page instead of a flash cookie because the list is long.
func RequirementTypeInitMeiyuanV1(ctx *context.Context) {
	result, err := odm_service.ApplyMeiyuanV1Config(ctx, ctx.Doer)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/requirement-types")
		return
	}
	view := &meiyuanInitView{Inserted: result.Inserted, Skipped: result.Skipped, Conflicts: result.Conflicts, Failed: result.Failed}
	switch {
	case len(view.Failed) > 0:
		ctx.Flash.Warning("美源 V1 需求配置部分未完成，请查看下方失败项后重试", true)
	case len(view.Inserted) == 0:
		ctx.Flash.Info("美源 V1 需求配置已齐全，没有新增，现有配置未改动", true)
	default:
		ctx.Flash.Success("美源 V1 需求配置已补齐，现有配置未改动", true)
	}
	ctx.Data["MeiyuanInitResult"] = view
	renderRequirementTypes(ctx)
}

// RequirementTypeInitMeiyuanV2 installs schema v2 and action item template
// v2 (with fixed initiation fields) of every existing Meiyuan requirement
// category and enables them as a pair. A higher active version or different
// existing content is reported as a conflict and the current configuration
// is kept. The result is rendered on the page, apart from the V1 result.
func RequirementTypeInitMeiyuanV2(ctx *context.Context) {
	result, err := odm_service.ApplyMeiyuanV2Config(ctx, ctx.Doer)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/requirement-types")
		return
	}
	switch {
	case len(result.Failed) > 0:
		ctx.Flash.Warning("美源 V2 需求配置部分未完成，请查看下方失败项后重试", true)
	case len(result.Conflicts) > 0:
		ctx.Flash.Warning("美源 V2 需求配置有冲突项，已保留现有配置，请查看下方冲突说明", true)
	case len(result.Inserted) == 0:
		ctx.Flash.Info("美源 V2 需求配置已齐全并配套启用，现有配置未改动", true)
	default:
		ctx.Flash.Success("美源 V2 需求配置已安装并配套启用，V1 配置未改动", true)
	}
	ctx.Data["MeiyuanV2InitResult"] = result
	renderRequirementTypes(ctx)
}

func RequirementFollowupTypes(ctx *context.Context) {
	types, err := odm_model.ListRequirementFollowupTypes(ctx, false)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "工作事项跟进类型"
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
		ctx.Flash.Success("工作事项跟进类型已保存")
	}
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/requirement-followup-types")
}
