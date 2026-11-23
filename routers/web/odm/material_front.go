// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplFrontMaterialList   templates.TplName = "odm/material_list"
	tplFrontMaterialDetail templates.TplName = "odm/material_detail"
)

// FrontMaterialList is the signed-in material library list.
func FrontMaterialList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	pageSize := 20
	keyword := ctx.FormTrim("q")

	materials, total, err := odm_service.ListMaterials(ctx, odm_model.MaterialListOptions{
		Keyword:  keyword,
		Status:   "enabled",
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "物料库"
	ctx.Data["Materials"] = materials
	ctx.Data["Keyword"] = keyword
	ctx.Data["Total"] = total
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()
	ctx.HTML(http.StatusOK, tplFrontMaterialList)
}

// FrontMaterialDetail shows one material and the product branches/versions that use it.
func FrontMaterialDetail(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	material, err := odm_service.GetMaterial(ctx, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	attributes, err := odm_service.MaterialAttributeDisplays(ctx, material)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	participations, err := odm_service.ListMaterialProductParticipations(ctx, ctx.Doer, material.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = material.MaterialName
	ctx.Data["Material"] = material
	ctx.Data["Participations"] = participations
	ctx.Data["MaterialAttributes"] = attributes
	ctx.HTML(http.StatusOK, tplFrontMaterialDetail)
}
