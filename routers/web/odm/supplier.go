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
	tplSupplierList templates.TplName = "admin/odm/supplier_list"
	tplSupplierEdit templates.TplName = "admin/odm/supplier_edit"
)

func SupplierList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}

	pageSize := setting.UI.Admin.UserPagingNum
	if pageSize <= 0 {
		pageSize = 20
	}

	keyword := ctx.FormTrim("q")
	status := ctx.FormTrim("status")

	if status != "" && status != "enabled" && status != "disabled" {
		status = ""
	}

	suppliers, total, err := odm_service.ListSuppliersForUser(
		ctx,
		ctx.Doer,
		odm_model.SupplierListOptions{
			Keyword:  keyword,
			Status:   status,
			Page:     page,
			PageSize: pageSize,
		},
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "供应商管理"
	ctx.Data["Suppliers"] = suppliers
	ctx.Data["Keyword"] = keyword
	ctx.Data["Status"] = status
	ctx.Data["Total"] = total
	ctx.Data["PageIsAdminODMSuppliers"] = true

	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()

	ctx.HTML(http.StatusOK, tplSupplierList)
}

func SupplierNew(ctx *context.Context) {
	ctx.Data["Title"] = "新增供应商"
	ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	ctx.Data["PageIsAdminODMSuppliers"] = true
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
	ctx.Data["PageIsAdminODMSuppliers"] = true
	ctx.HTML(http.StatusOK, tplSupplierEdit)
}

func SupplierCreate(ctx *context.Context) {
	input := readSupplierInput(ctx)

	result, err := odm_service.CreateSupplier(ctx, ctx.Doer, input)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/suppliers/new")
		return
	}

	reportApprovalResult(ctx, "供应商创建成功", result)
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/suppliers")
}

func SupplierUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	input := readSupplierInput(ctx)

	if err := odm_service.UpdateSupplier(ctx, ctx.Doer, id, input); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/suppliers/" + ctx.PathParam("id") + "/edit")
		return
	}

	ctx.Flash.Success("供应商更新成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/suppliers")
}

func SupplierUpdateStatus(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	if err := odm_service.SetSupplierStatus(ctx, id, ctx.FormTrim("status")); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/suppliers")
		return
	}

	ctx.Flash.Success("供应商状态更新成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/suppliers")
}

func SupplierDelete(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	if err := odm_service.RemoveSupplier(ctx, ctx.Doer, id); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/suppliers")
		return
	}

	ctx.Flash.Success("供应商删除成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/suppliers")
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
