// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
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
	if !prepareMaterialListColumns(ctx) {
		return
	}
	page := listPageNum(ctx, "page")
	pageSize := resolveListPageSize(ctx, "material")
	keyword := ctx.FormTrim("q")
	grid := materialGrid(ctx)

	// T21：物料库只展示物料。旧链接中的 tab=products、tab=all 等参数一律忽略；
	// 状态列默认只看启用，询价状态等改用列头筛选。
	materials, total, err := odm_service.ListMaterialsForUser(ctx, ctx.Doer, odm_model.MaterialListOptions{
		Keyword:  keyword,
		Page:     page,
		PageSize: pageSize,
		ListSpec: grid.Spec(),
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	if err := odm_service.AttachMaterialStockSummaries(ctx, ctx.Doer, materials); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "物料库"
	ctx.Data["Materials"] = materials
	ctx.Data["Keyword"] = keyword
	ctx.Data["Total"] = total
	publishListPager(ctx, "material", total, page, pageSize)
	batch := publishListTools(ctx, "material", "/odm/materials", materialBatchActions()...)
	publishListToolbar(ctx, materialToolbar, grid, batch)
	rememberListQuery(ctx, "/odm/materials", listReturnCookieMaterials)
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
	assignListReturnURL(ctx, "/odm/materials", listReturnCookieMaterials)
	if err := odm_service.AttachMaterialStockSummaries(ctx, ctx.Doer, []*odm_model.Material{material}); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	stockTab := ctx.FormTrim("tab") == "stock"
	ctx.Data["StockTab"] = stockTab
	if stockTab {
		count, err := odm_service.CountMaterialStock(ctx, id)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		size := resolveListPageSize(ctx, "material_detail")
		pager := newListPager(ctx, "material_detail", "stock_page", count, listPageNum(ctx, "stock_page"), size)
		rows, err := odm_service.ListMaterialStockPage(ctx, id, pager.Current, size)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["StockRows"], ctx.Data["StockPager"] = rows, pager
	}
	participations, err := odm_service.ListMaterialProductParticipations(ctx, ctx.Doer, material.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	measurement, err := odm_service.MaterialMeasurementOptions(ctx, "", "")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["QuantityUnitLabels"] = measurement.UnitLabels
	ctx.Data["Title"] = material.MaterialName
	ctx.Data["Material"] = material
	ctx.Data["Participations"], ctx.Data["ParticipationPager"] = paginateList(ctx, "material_detail", "participation_page", participations)
	ctx.Data["MaterialExtView"] = odm_service.MaterialExtForDisplay(ctx, material)
	files, err := odm_service.ListMaterialFiles(ctx, id, 0, 0)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	// T21: the album holds the material's images and videos (old images
	// included); plain files stay in「资料附件」.
	album, plainFiles := odm_service.SplitMaterialMedia(files)
	if err := odm_service.ResolveMaterialCovers(ctx, []*odm_model.Material{material}); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["AlbumMedia"] = album
	ctx.Data["MaterialCoverID"] = material.CoverID
	ctx.Data["AlbumMaxItems"] = odm_service.MaterialAlbumMaxItems
	ctx.Data["AttachmentMaxFiles"] = setting.Attachment.MaxFiles
	ctx.Data["AttachmentMaxSize"] = setting.Attachment.MaxSize
	ctx.Data["MaterialFiles"] = plainFiles
	inquiries, err := odm_service.ListMaterialInquiries(ctx, ctx.Doer, id)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Inquiries"], ctx.Data["InquiryPager"] = paginateList(ctx, "material_detail", "inquiry_page", inquiries)
	// 询价概况：进行中询价单取 ID 最大的一张；当前有效单价取 ID 最大的
	// 已完成且有有效单价的询价单（与 T10 成本取价一致）。
	var openInquiry, effectiveInquiry *odm_model.MaterialInquiry
	for _, inquiry := range inquiries {
		if inquiry == nil {
			continue
		}
		switch inquiry.Status {
		case odm_model.MaterialInquiryProcessing:
			if openInquiry == nil || inquiry.ID > openInquiry.ID {
				openInquiry = inquiry
			}
		case odm_model.MaterialInquiryCompleted:
			if inquiry.EffectiveQuoteID > 0 && (effectiveInquiry == nil || inquiry.ID > effectiveInquiry.ID) {
				effectiveInquiry = inquiry
			}
		}
	}
	var effectiveQuote *odm_model.MaterialInquirySupplier
	if effectiveInquiry != nil {
		effectiveQuote = effectiveInquiry.Effective
		if effectiveQuote == nil {
			for _, quote := range effectiveInquiry.Quotes {
				if quote != nil && quote.ID == effectiveInquiry.EffectiveQuoteID {
					effectiveQuote = quote
					break
				}
			}
		}
	}
	ctx.Data["MaterialOpenInquiry"] = openInquiry
	ctx.Data["MaterialEffectiveInquiry"] = effectiveInquiry
	ctx.Data["MaterialEffectiveQuote"] = effectiveQuote
	if err := attachMaterialCategoryOwner(ctx, material.CategoryID); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.HTML(http.StatusOK, tplFrontMaterialDetail)
}

// FrontCatalogProductDetail keeps old material-library product links working.
// T21：物料库不再展示产品。旧目录链接转到产品工程的正式发布页签，release_id
// 忽略；权限由产品工程自行判断，无权限或产品不存在时返回 404。
func FrontCatalogProductDetail(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	ctx.Redirect(fmt.Sprintf("%s/odm/products/%d?tab=releases", setting.AppSubURL, id))
}
