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

// leadStageTypeOptionView is one requirement category checkbox of a stage.
type leadStageTypeOptionView struct {
	Code    string
	Name    string
	Checked bool
}

// leadStageAdminView is one stage row of the admin page. OtherCodes are
// saved codes whose category is disabled or gone; they are dropped when the
// stage is saved again.
type leadStageAdminView struct {
	ID         int64
	Code       string
	Name       string
	SortOrder  int
	Enabled    bool
	Types      []leadStageTypeOptionView
	OtherCodes []string
}

// leadStageOptionView is one option of the lead form stage select.
type leadStageOptionView struct {
	Code     string
	Name     string
	Disabled bool
}

// LeadStages renders the lead business stage admin page (T01/T03).
func LeadStages(ctx *context.Context) {
	stages, err := odm_model.ListLeadStages(ctx, false)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	types, err := odm_model.ListRequirementTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	enabledTypes := make([]*odm_model.RequirementType, 0, len(types))
	for _, typ := range types {
		if typ.Status == "enabled" && typ.Code != "" {
			enabledTypes = append(enabledTypes, typ)
		}
	}
	newTypes := make([]leadStageTypeOptionView, 0, len(enabledTypes))
	for _, typ := range enabledTypes {
		newTypes = append(newTypes, leadStageTypeOptionView{Code: typ.Code, Name: typ.Name})
	}
	views := make([]leadStageAdminView, 0, len(stages))
	for _, stage := range stages {
		saved := map[string]bool{}
		for _, code := range stage.RequirementTypeCodeList() {
			saved[code] = true
		}
		view := leadStageAdminView{
			ID: stage.ID, Code: stage.Code, Name: stage.Name, SortOrder: stage.SortOrder, Enabled: stage.Enabled,
			Types: make([]leadStageTypeOptionView, 0, len(enabledTypes)),
		}
		shown := map[string]bool{}
		for _, typ := range enabledTypes {
			shown[typ.Code] = true
			view.Types = append(view.Types, leadStageTypeOptionView{Code: typ.Code, Name: typ.Name, Checked: saved[typ.Code]})
		}
		for _, code := range stage.RequirementTypeCodeList() {
			if !shown[code] {
				view.OtherCodes = append(view.OtherCodes, code)
			}
		}
		views = append(views, view)
	}
	ctx.Data["Title"] = "线索业务阶段"
	ctx.Data["PageIsAdminODMLeadStages"] = true
	ctx.Data["LeadStages"] = views
	ctx.Data["LeadStageNewTypes"] = newTypes
	ctx.HTML(http.StatusOK, templates.TplName("admin/odm/lead_stages"))
}

// LeadStageSave creates or updates one stage.
func LeadStageSave(ctx *context.Context) {
	err := odm_service.SaveLeadStage(ctx, ctx.FormInt64("id"), ctx.FormTrim("code"), ctx.FormTrim("name"),
		ctx.FormTrim("status"), ctx.FormInt("sort_order"), ctx.FormStrings("requirement_type_codes"))
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("线索业务阶段已保存")
	}
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/lead-stages")
}

// leadStageOptions returns the enabled stages for the lead form, plus the
// lead's current stage when it has since been disabled or removed.
func leadStageOptions(ctx *context.Context, current string) ([]leadStageOptionView, error) {
	stages, err := odm_model.ListLeadStages(ctx, false)
	if err != nil {
		return nil, err
	}
	options := make([]leadStageOptionView, 0, len(stages))
	found := current == ""
	for _, stage := range stages {
		if stage.Code == current {
			found = true
			options = append(options, leadStageOptionView{Code: stage.Code, Name: stage.Name, Disabled: !stage.Enabled})
			continue
		}
		if stage.Enabled {
			options = append(options, leadStageOptionView{Code: stage.Code, Name: stage.Name})
		}
	}
	if !found {
		options = append(options, leadStageOptionView{Code: current, Name: current, Disabled: true})
	}
	return options, nil
}

// leadStageLabel returns the display name of a lead's stage.
func leadStageLabel(ctx *context.Context, code string) string {
	if code == "" {
		return ""
	}
	stage, err := odm_model.GetLeadStageByCode(ctx, code)
	if err != nil || stage == nil {
		return code + "（无效）"
	}
	if !stage.Enabled {
		return stage.Name + "（已停用）"
	}
	return stage.Name
}
