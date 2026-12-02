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

const (
	tplSupplierList templates.TplName = "odm/supplier_list"
	tplSupplierEdit templates.TplName = "odm/supplier_form"
)

const supplierListPath = "/odm/suppliers"

func SupplierList(ctx *context.Context) {
	page := listPageNum(ctx, "page")
	pageSize := resolveListPageSize(ctx, "supplier")

	keyword := ctx.FormTrim("q")
	// 状态改用列头筛选（旧的 status 下拉已移除）。
	grid := supplierGrid(ctx)

	suppliers, total, err := odm_service.ListSuppliersForUser(
		ctx,
		ctx.Doer,
		odm_model.SupplierListOptions{
			Keyword:  keyword,
			Page:     page,
			PageSize: pageSize,
			ListSpec: grid.Spec(),
		},
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "供应商管理"
	ctx.Data["Suppliers"] = suppliers
	ctx.Data["Keyword"] = keyword
	ctx.Data["Total"] = total
	ctx.Data["PageIsODMSuppliers"] = true

	publishListPager(ctx, "supplier", total, page, pageSize)
	batch := publishListBatch(ctx, "supplier", supplierListPath)
	publishListToolbar(ctx, supplierToolbar, grid, batch)
	rememberListQuery(ctx, supplierListPath, listReturnCookieSuppliers)

	ctx.HTML(http.StatusOK, tplSupplierList)
}

func SupplierNew(ctx *context.Context) {
	ctx.Data["Title"] = "新增供应商"
	ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	ctx.Data["PageIsODMSuppliers"] = true
	ctx.HTML(http.StatusOK, tplSupplierEdit)
}

func SupplierEdit(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	supplier, err := odm_service.GetSupplierForUser(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}

	ctx.Data["Title"] = "编辑供应商"
	ctx.Data["Supplier"] = supplier
	ctx.Data["PageIsODMSuppliers"] = true
	ctx.HTML(http.StatusOK, tplSupplierEdit)
}

func SupplierCreate(ctx *context.Context) {
	input := readSupplierInput(ctx)
	// A new supplier starts enabled; disabling has its own button.
	input.Status = "enabled"

	result, err := odm_service.CreateSupplier(ctx, ctx.Doer, input)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + supplierListPath + "/new")
		return
	}

	reportApprovalResult(ctx, "供应商创建成功", result)
	ctx.Redirect(setting.AppSubURL + supplierListPath)
}

func SupplierUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	supplier, err := odm_service.GetSupplierForUser(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}

	input := readSupplierInput(ctx)
	// Enabling or disabling has its own button; editing keeps the status.
	input.Status = supplier.Status

	if err := odm_service.UpdateSupplier(ctx, ctx.Doer, id, input); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + supplierListPath + "/" + ctx.PathParam("id") + "/edit")
		return
	}

	ctx.Flash.Success("供应商更新成功")
	ctx.Redirect(setting.AppSubURL + supplierListPath)
}

func SupplierUpdateStatus(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	if _, err := odm_service.GetSupplierForUser(ctx, ctx.Doer, id); err != nil {
		ctx.NotFound()
		return
	}

	if err := odm_service.SetSupplierStatus(ctx, id, ctx.FormTrim("status")); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + supplierListPath)
		return
	}

	ctx.Flash.Success("供应商状态更新成功")
	ctx.Redirect(setting.AppSubURL + supplierListPath)
}

func SupplierDelete(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	if err := odm_service.RemoveSupplier(ctx, ctx.Doer, id); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + supplierListPath)
		return
	}

	ctx.Flash.Success("供应商删除成功")
	ctx.Redirect(setting.AppSubURL + supplierListPath)
}

func readSupplierInput(ctx *context.Context) odm_service.SupplierInput {
	return odm_service.SupplierInput{
		SupplierCode: ctx.FormTrim("supplier_code"),
		SupplierName: ctx.FormTrim("supplier_name"),
		Status:       ctx.FormTrim("status"),
		Remark:       ctx.FormTrim("remark"),
		SubmitToken:  ctx.FormString("submit_token"),
	}
}
