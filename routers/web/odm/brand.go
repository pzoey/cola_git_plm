// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"net/http"
	"strconv"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplAdminBrandList templates.TplName = "admin/odm/brand_list"
	tplAdminBrandEdit templates.TplName = "admin/odm/brand_edit"
	tplBrandList      templates.TplName = "odm/brand_list"
	tplBrandDetail    templates.TplName = "odm/brand_detail"
	tplBrandEdit      templates.TplName = "odm/brand_edit"
)

const brandPageSize = 20

func readBrandInput(ctx *context.Context) odm_service.BrandInput {
	var customerID int64
	if raw := ctx.FormTrim("customer_id"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			customerID = -1 // Reject malformed IDs instead of silently dropping the scope.
		} else {
			customerID = parsed
		}
	}
	return odm_service.BrandInput{
		CustomerID:  customerID,
		BrandName:   ctx.FormTrim("brand_name"),
		Description: ctx.FormTrim("description"),
		LogoURL:     ctx.FormTrim("logo_url"),
		Status:      ctx.FormTrim("status"),
		Positioning: ctx.FormTrim("positioning"),
		SubmitToken: ctx.FormString("submit_token"),
	}
}

// loadBrandCustomers provides the customer selector of brand list filters.
func loadBrandCustomers(ctx *context.Context, customerID int64) bool {
	customers, _, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{
		Page: 1, PageSize: 1000,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	ctx.Data["BrandCustomers"], ctx.Data["SelectedCustomerID"] = customers, customerID
	return true
}

// loadBrandFormCustomers lists enabled customers for create and edit forms, and
// keeps the currently selected customer even if it is disabled so an edit form
// can still display it.
func loadBrandFormCustomers(ctx *context.Context, selectedID int64) bool {
	customers, _, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{
		Page: 1, PageSize: 1000, Status: "enabled",
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	if selectedID > 0 {
		found := false
		for _, customer := range customers {
			if customer.ID == selectedID {
				found = true
				break
			}
		}
		if !found {
			if current, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, selectedID); err == nil {
				customers = append([]*odm_model.Customer{current}, customers...)
			}
		}
	}
	ctx.Data["BrandCustomers"], ctx.Data["SelectedCustomerID"] = customers, selectedID
	return true
}

func renderBrandListPage(ctx *context.Context, admin bool) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	keyword := ctx.FormTrim("q")
	customerID := ctx.FormInt64("customer_id")
	status := ctx.FormTrim("status")
	if status != "" && !odm_model.IsValidBrandStatus(status) {
		status = ""
	}

	brands, total, err := odm_service.ListBrandsForUser(ctx, ctx.Doer, odm_model.BrandListOptions{
		Keyword:    keyword,
		CustomerID: customerID,
		Status:     status,
		Page:       page,
		PageSize:   brandPageSize,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	customerNames, err := odm_service.BrandCustomerNames(ctx, brands)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if !loadBrandCustomers(ctx, customerID) {
		return
	}

	ctx.Data["Title"] = "品牌库"
	ctx.Data["Brands"] = brands
	ctx.Data["CustomerNames"] = customerNames
	ctx.Data["Keyword"] = keyword
	ctx.Data["Status"] = status
	ctx.Data["Total"] = total
	ctx.Data["PageIsODMBrands"] = true
	ctx.Data["CanCreateBrand"] = odm_service.CanCreateBrand(ctx.Doer)
	ctx.Data["CanManageBrand"] = odm_service.CanManageBrand(ctx.Doer)
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(brandPageSize).
		CurPage(page).
		Build()

	if admin {
		ctx.Data["PageIsAdminODMBrands"] = true
		ctx.HTML(http.StatusOK, tplAdminBrandList)
		return
	}
	rememberListQuery(ctx, "/odm/brands", listReturnCookieBrands)
	ctx.HTML(http.StatusOK, tplBrandList)
}

// BrandList is the signed-in brand library.
func BrandList(ctx *context.Context) {
	renderBrandListPage(ctx, false)
}

// AdminBrandList is the administrator brand maintenance list.
func AdminBrandList(ctx *context.Context) {
	renderBrandListPage(ctx, true)
}

// BrandDetail shows one brand and the opportunities that reference it.
func BrandDetail(ctx *context.Context) {
	brand, ok := loadBrandForView(ctx)
	if !ok {
		return
	}
	customer, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, brand.CustomerID)
	if err != nil {
		ctx.NotFound()
		return
	}
	references, err := odm_model.CountProjectsByBrand(ctx, brand.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = brand.BrandName
	ctx.Data["PageIsODMBrands"] = true
	ctx.Data["Brand"], ctx.Data["BrandCustomer"], ctx.Data["BrandProjectCount"] = brand, customer, references
	ctx.Data["CanManageBrand"] = odm_service.CanManageBrand(ctx.Doer)
	assignListReturnURL(ctx, "/odm/brands", listReturnCookieBrands)
	ctx.HTML(http.StatusOK, tplBrandDetail)
}

func loadBrandForView(ctx *context.Context) (*odm_model.Brand, bool) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return nil, false
	}
	brand, err := odm_service.GetBrandForUser(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return nil, false
	}
	return brand, true
}

// BrandEdit renders the front brand form for customer master-data managers.
func BrandEdit(ctx *context.Context) {
	if !odm_service.CanManageBrand(ctx.Doer) {
		ctx.Flash.Error(odm_service.ErrBrandPermission.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/odm/brands")
		return
	}
	brand, ok := loadBrandForView(ctx)
	if !ok {
		return
	}
	renderBrandEditPage(ctx, tplBrandEdit, brand, odm_service.BrandInput{
		CustomerID:  brand.CustomerID,
		BrandName:   brand.BrandName,
		Description: brand.Description,
		LogoURL:     brand.LogoURL,
		Status:      brand.Status,
		Positioning: brand.Positioning,
	}, "")
}

// BrandUpdate saves the front brand form.
func BrandUpdate(ctx *context.Context) {
	brand, ok := loadBrandForView(ctx)
	if !ok {
		return
	}
	input := readBrandInput(ctx)
	if err := odm_service.UpdateBrand(ctx, ctx.Doer, brand.ID, input); err != nil {
		if errors.Is(err, odm_service.ErrBrandPermission) {
			ctx.Flash.Error(err.Error(), true)
			ctx.Redirect(setting.AppSubURL + "/odm/brands")
			return
		}
		renderBrandEditPage(ctx, tplBrandEdit, brand, input, err.Error())
		return
	}
	ctx.Flash.Success("品牌已更新")
	ctx.Redirect(setting.AppSubURL + "/odm/brands/" + strconv.FormatInt(brand.ID, 10))
}

// BrandNew renders the front-office brand create form.
func BrandNew(ctx *context.Context) {
	if !odm_service.CanCreateBrand(ctx.Doer) {
		ctx.Flash.Error(odm_service.ErrBrandPermission.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/odm/brands")
		return
	}
	renderBrandEditPage(ctx, tplBrandEdit, nil, odm_service.BrandInput{
		CustomerID: ctx.FormInt64("customer_id"),
		Status:     odm_model.BrandStatusEnabled,
	}, "")
}

// BrandCreate saves a brand from the front-office create form.
func BrandCreate(ctx *context.Context) {
	input := readBrandInput(ctx)
	brand, err := odm_service.CreateBrand(ctx, ctx.Doer, input)
	if err != nil {
		if errors.Is(err, odm_service.ErrBrandPermission) {
			ctx.Flash.Error(err.Error(), true)
			ctx.Redirect(setting.AppSubURL + "/odm/brands")
			return
		}
		renderBrandEditPage(ctx, tplBrandEdit, nil, input, err.Error())
		return
	}
	reportApprovalStatus(ctx, "品牌「"+brand.BrandName+"」已新增", brand.IsApproved)
	if brand.ID <= 0 {
		ctx.Redirect(setting.AppSubURL + "/odm/brands")
		return
	}
	ctx.Redirect(setting.AppSubURL + "/odm/brands/" + strconv.FormatInt(brand.ID, 10))
}

// CustomerBrandCreate keeps the old customer-scoped create URL working by
// sending the caller to the brand create page with that customer preselected.
func CustomerBrandCreate(ctx *context.Context) {
	customerID := ctx.PathParamInt64("id")
	if customerID <= 0 {
		ctx.NotFound()
		return
	}
	ctx.Redirect(setting.AppSubURL + "/odm/brands/new?customer_id=" + strconv.FormatInt(customerID, 10))
}

// BrandInlineCreate backs the "新增品牌" dialog of the opportunity form. It
// answers JSON so the new brand can be selected without leaving the form.
func BrandInlineCreate(ctx *context.Context) {
	input := readBrandInput(ctx)
	brand, err := odm_service.CreateBrand(ctx, ctx.Doer, input)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, odm_service.ErrBrandPermission) {
			status = http.StatusForbidden
		}
		ctx.JSON(status, map[string]any{"error": err.Error()})
		return
	}
	ctx.JSON(http.StatusOK, map[string]any{
		"data": map[string]any{
			"id":          brand.ID,
			"name":        brand.BrandName,
			"customer_id": brand.CustomerID,
			"status":      brand.Status,
			"approved":    brand.IsApproved,
		},
	})
}

func AdminBrandNew(ctx *context.Context) {
	renderBrandEditPage(ctx, tplAdminBrandEdit, nil, odm_service.BrandInput{Status: odm_model.BrandStatusEnabled}, "")
}

func AdminBrandCreate(ctx *context.Context) {
	input := readBrandInput(ctx)
	brand, err := odm_service.CreateBrand(ctx, ctx.Doer, input)
	if err != nil {
		renderBrandEditPage(ctx, tplAdminBrandEdit, nil, input, err.Error())
		return
	}
	reportApprovalStatus(ctx, "品牌「"+brand.BrandName+"」创建成功", brand.IsApproved)
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/brands")
}

func AdminBrandEdit(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	brand, err := odm_service.GetBrandForUser(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	renderBrandEditPage(ctx, tplAdminBrandEdit, brand, odm_service.BrandInput{
		CustomerID:  brand.CustomerID,
		BrandName:   brand.BrandName,
		Description: brand.Description,
		LogoURL:     brand.LogoURL,
		Status:      brand.Status,
		Positioning: brand.Positioning,
	}, "")
}

func AdminBrandUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	brand, err := odm_service.GetBrandForUser(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	input := readBrandInput(ctx)
	if err := odm_service.UpdateBrand(ctx, ctx.Doer, id, input); err != nil {
		if errors.Is(err, odm_service.ErrBrandPermission) {
			ctx.Flash.Error(err.Error(), true)
			ctx.Redirect(setting.AppSubURL + "/-/admin/odm/brands")
			return
		}
		renderBrandEditPage(ctx, tplAdminBrandEdit, brand, input, err.Error())
		return
	}
	ctx.Flash.Success("品牌已更新")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/brands")
}

func AdminBrandUpdateStatus(ctx *context.Context) {
	err := odm_service.SetBrandStatus(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.FormTrim("status"))
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/brands")
		return
	}
	ctx.Flash.Success("品牌状态更新成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/brands")
}

func AdminBrandDelete(ctx *context.Context) {
	err := odm_service.RemoveBrand(ctx, ctx.Doer, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/brands")
		return
	}
	ctx.Flash.Success("品牌删除成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/brands")
}

func renderBrandEditPage(ctx *context.Context, tpl templates.TplName, brand *odm_model.Brand, input odm_service.BrandInput, errorMsg string) {
	ctx.Data["Brand"], ctx.Data["BrandForm"], ctx.Data["ErrorMsg"] = brand, input, errorMsg
	ctx.Data["PageIsODMBrands"] = true
	ctx.Data["BrandPositionings"] = odm_model.BrandPositionings
	if tpl == tplAdminBrandEdit {
		ctx.Data["PageIsAdminODMBrands"] = true
	}
	if brand != nil {
		ctx.Data["Title"] = "维护品牌 · " + brand.BrandName
		references, err := odm_model.CountProjectsByBrand(ctx, brand.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["BrandProjectCount"] = references
		ctx.Data["BrandCustomerLocked"] = references > 0
	} else {
		ctx.Data["Title"] = "新增品牌"
		ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	}
	if !loadBrandFormCustomers(ctx, input.CustomerID) {
		return
	}
	ctx.HTML(http.StatusOK, tpl)
}
