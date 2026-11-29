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
	inquiryStatus := ctx.FormTrim("inquiry_status")
	if inquiryStatus != "" && !odm_model.ValidMaterialInquiryStatus(inquiryStatus) {
		ctx.HTTPError(http.StatusBadRequest, "询价状态无效")
		return
	}
	ctx.Data["InquiryStatus"] = inquiryStatus
	tab := ctx.FormTrim("tab")
	if tab == "" {
		tab = odm_service.MaterialLibraryTabMaterials
	}

	items, total, err := odm_service.ListMaterialLibrary(ctx, ctx.Doer, tab, keyword, inquiryStatus, page, pageSize)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "物料库"
	ctx.Data["LibraryItems"] = items
	ctx.Data["LibraryTab"] = tab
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
	material, err := odm_service.EnsureMaterialAccess(ctx, ctx.Doer, id)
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
	ctx.Data["MaterialExtView"] = odm_service.MaterialExtForDisplay(ctx, material)
	files, err := odm_service.ListMaterialFiles(ctx, id, 0, 0)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["MaterialFiles"] = files
	inquiries, err := odm_service.ListMaterialInquiries(ctx, ctx.Doer, id)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Inquiries"] = inquiries
	if err := attachMaterialCategoryOwner(ctx, material.CategoryID); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.HTML(http.StatusOK, tplFrontMaterialDetail)
}

func FrontCatalogProductDetail(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	detail, err := odm_service.GetCatalogProductDetail(ctx, ctx.Doer, id, ctx.FormInt64("release_id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	ctx.Data["Title"] = detail.Product.ProductName
	ctx.Data["Catalog"] = detail
	ctx.HTML(http.StatusOK, "odm/catalog_product_detail")
}
