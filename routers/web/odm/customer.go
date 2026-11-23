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
	tplAdminCustomerList templates.TplName = "admin/odm/customer_list"
	tplAdminCustomerEdit templates.TplName = "admin/odm/customer_edit"
	tplCustomerList      templates.TplName = "odm/customer_list"
	tplCustomerDetail    templates.TplName = "odm/customer_detail"
)

func CustomerList(ctx *context.Context) {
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

	customers, total, err := odm_service.ListCustomers(ctx, odm_model.CustomerListOptions{
		Keyword:  keyword,
		Status:   status,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "客户管理"
	ctx.Data["Customers"] = customers
	ctx.Data["Keyword"] = keyword
	ctx.Data["Status"] = status
	ctx.Data["Total"] = total
	ctx.Data["PageIsAdminODMCustomers"] = true
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()
	ctx.HTML(http.StatusOK, tplAdminCustomerList)
}

func CustomerNew(ctx *context.Context) {
	ctx.Data["CustomerForm"] = odm_service.CustomerInput{Status: "enabled"}
	ctx.Data["Title"] = "新增客户"
	ctx.Data["PageIsAdminODMCustomers"] = true
	ctx.HTML(http.StatusOK, tplAdminCustomerEdit)
}

func CustomerEdit(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	customer, err := odm_service.GetCustomer(ctx, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	ctx.Data["Title"] = "编辑客户"
	ctx.Data["Customer"] = customer
	ctx.Data["CustomerForm"] = customer
	ctx.Data["PageIsAdminODMCustomers"] = true
	ctx.HTML(http.StatusOK, tplAdminCustomerEdit)
}

func CustomerCreate(ctx *context.Context) {
	input := readCustomerInput(ctx)
	if err := odm_service.CreateCustomer(ctx, input); err != nil {
		renderCustomerInputError(ctx, nil, input, err)
		return
	}
	ctx.Flash.Success("客户创建成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/customers")
}

func CustomerUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	customer, err := odm_service.GetCustomer(ctx, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	input := readCustomerInput(ctx)
	if err := odm_service.UpdateCustomer(ctx, id, input); err != nil {
		renderCustomerInputError(ctx, customer, input, err)
		return
	}
	ctx.Flash.Success("客户更新成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/customers")
}

func CustomerUpdateStatus(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	if err := odm_service.SetCustomerStatus(ctx, id, ctx.FormTrim("status")); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/customers")
		return
	}
	ctx.Flash.Success("客户状态更新成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/customers")
}

func CustomerDelete(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	if err := odm_service.RemoveCustomer(ctx, id); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/customers")
		return
	}
	ctx.Flash.Success("客户删除成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/customers")
}

func readCustomerInput(ctx *context.Context) odm_service.CustomerInput {
	return odm_service.CustomerInput{
		CustomerCode: ctx.FormTrim("customer_code"),
		CustomerName: ctx.FormTrim("customer_name"),
		Country:      ctx.FormTrim("country"),
		ContactName:  ctx.FormTrim("contact_name"),
		ContactPhone: ctx.FormTrim("contact_phone"),
		ContactEmail: ctx.FormTrim("contact_email"),
		Address:      ctx.FormTrim("address"),
		Status:       ctx.FormTrim("status"),
		Remark:       ctx.FormTrim("remark"),
	}
}

// FrontCustomerList is the signed-in customer library list.
func FrontCustomerList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	pageSize := 20
	keyword := ctx.FormTrim("q")

	customers, total, err := odm_service.ListCustomers(ctx, odm_model.CustomerListOptions{
		Keyword:  keyword,
		Status:   "enabled",
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "客户库"
	ctx.Data["Customers"] = customers
	ctx.Data["Keyword"] = keyword
	ctx.Data["Total"] = total
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()
	ctx.HTML(http.StatusOK, tplCustomerList)
}

// FrontCustomerDetail shows one customer and the projects that use it.
func FrontCustomerDetail(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	customer, err := odm_service.GetCustomer(ctx, id)
	if err != nil {
		ctx.NotFound()
		return
	}

	projects, err := odm_service.ListCustomerProjects(ctx, customer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = customer.CustomerName
	ctx.Data["Customer"] = customer
	ctx.Data["Projects"] = projects
	ctx.HTML(http.StatusOK, tplCustomerDetail)
}

// CustomerSearchCandidates returns enabled customers for the project-create search box.
func CustomerSearchCandidates(ctx *context.Context) {
	keyword := ctx.FormTrim("q")
	customers, _, err := odm_service.ListCustomers(ctx, odm_model.CustomerListOptions{
		Keyword:  keyword,
		Status:   "enabled",
		Page:     1,
		PageSize: setting.UI.MembersPagingNum,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	data := make([]map[string]any, 0, len(customers))
	for _, customer := range customers {
		data = append(data, map[string]any{
			"id":   customer.ID,
			"name": customer.CustomerName,
			"code": customer.CustomerCode,
		})
	}
	ctx.JSON(http.StatusOK, map[string]any{"data": data})
}

func renderCustomerInputError(ctx *context.Context, original *odm_model.Customer, input odm_service.CustomerInput, inputErr error) {
	ctx.Data["Title"], ctx.Data["PageIsAdminODMCustomers"] = "维护客户", true
	ctx.Data["Customer"], ctx.Data["CustomerForm"] = original, input
	if original != nil {
		input.CustomerCode = original.CustomerCode
		ctx.Data["CustomerForm"] = input
	}
	ctx.Data["ErrorMsg"] = inputErr.Error()
	ctx.HTML(http.StatusOK, tplAdminCustomerEdit)
}
