// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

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

// readBrandInput reads every brand field. customer_id is only the initial owner
// customer of a new brand; editing never moves the ownership relation.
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
		CustomerID:        customerID,
		BrandCode:         ctx.FormTrim("brand_code"),
		Positioning:       ctx.FormTrim("positioning"),
		BrandName:         ctx.FormTrim("brand_name"),
		BrandNameEn:       ctx.FormTrim("brand_name_en"),
		LogoURL:           ctx.FormTrim("logo_url"),
		Website:           ctx.FormTrim("website"),
		Country:           ctx.FormTrim("country"),
		BrandPositioning:  ctx.FormTrim("brand_positioning"),
		BrandLevel:        ctx.FormTrim("brand_level"),
		BrandType:         ctx.FormTrim("brand_type"),
		ProductCategories: strings.Join(ctx.Req.Form["product_categories"], ","),
		TargetConsumers:   strings.Join(ctx.Req.Form["target_consumers"], ","),
		TargetMarkets:     strings.Join(ctx.Req.Form["target_markets"], ","),
		SalesChannels:     strings.Join(ctx.Req.Form["sales_channels"], ","),
		Description:       ctx.FormTrim("description"),
		Status:            ctx.FormTrim("status"),
		SubmitToken:       ctx.FormString("submit_token"),
	}
}

func brandInputFromModel(brand *odm_model.Brand) odm_service.BrandInput {
	if brand == nil {
		return odm_service.BrandInput{Status: odm_model.BrandStatusEnabled}
	}
	return odm_service.BrandInput{
		CustomerID:        brand.CustomerID,
		BrandCode:         brand.BrandCode,
		Positioning:       brand.Positioning,
		BrandName:         brand.BrandName,
		BrandNameEn:       brand.BrandNameEn,
		LogoURL:           brand.LogoURL,
		Website:           brand.Website,
		Country:           brand.Country,
		BrandPositioning:  brand.BrandPositioning,
		BrandLevel:        brand.BrandLevel,
		BrandType:         brand.BrandType,
		ProductCategories: brand.ProductCategories,
		TargetConsumers:   brand.TargetConsumers,
		TargetMarkets:     brand.TargetMarkets,
		SalesChannels:     brand.SalesChannels,
		Description:       brand.Description,
		Status:            brand.Status,
	}
}

// loadBrandCustomers provides the customer selector of brand forms and filters.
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
	brandType := ctx.FormTrim("brand_type")
	brandLevel := ctx.FormTrim("brand_level")

	brands, total, err := odm_service.ListBrandsForUser(ctx, ctx.Doer, odm_model.BrandListOptions{
		Keyword:    keyword,
		CustomerID: customerID,
		Status:     status,
		BrandType:  brandType,
		BrandLevel: brandLevel,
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
	brandIDs := make([]int64, 0, len(brands))
	for _, brand := range brands {
		brandIDs = append(brandIDs, brand.ID)
	}
	customerCounts, err := odm_model.CustomerBrandRelationCounts(ctx, brandIDs)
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
	ctx.Data["CustomerCounts"] = customerCounts
	ctx.Data["Keyword"] = keyword
	ctx.Data["Status"] = status
	ctx.Data["BrandType"] = brandType
	ctx.Data["BrandLevel"] = brandLevel
	ctx.Data["Total"] = total
	ctx.Data["PageIsODMBrands"] = true
	ctx.Data["CanCreateBrand"] = odm_service.CanCreateBrand(ctx.Doer)
	ctx.Data["CanManageBrand"] = odm_service.CanManageBrand(ctx.Doer)
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(brandPageSize).
		CurPage(page).
		Build()
	if !loadDictBundle(ctx) {
		return
	}

	if admin {
		ctx.Data["PageIsAdminODMBrands"] = true
		ctx.HTML(http.StatusOK, tplAdminBrandList)
		return
	}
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

// BrandDetail shows one brand, its customer relations, opportunities and the
// products those opportunities reference.
func BrandDetail(ctx *context.Context) {
	brand, ok := loadBrandForView(ctx)
	if !ok {
		return
	}
	relations, err := odm_service.ListBrandCustomerRelations(ctx, ctx.Doer, brand.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	projects, err := odm_model.ListProjectsByBrand(ctx, brand.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if len(projects) > 20 {
		projects = projects[:20]
	}
	projectTotal, err := odm_model.CountProjectsByBrand(ctx, brand.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	products, productTotal, err := odm_model.ListBrandProducts(ctx, brand.ID, 20)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	customers, _, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{Page: 1, PageSize: 1000})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = brand.BrandName
	ctx.Data["PageIsODMBrands"] = true
	ctx.Data["Brand"] = brand
	ctx.Data["BrandRelations"] = relations
	ctx.Data["BrandProjects"] = projects
	ctx.Data["BrandProjectCount"] = projectTotal
	ctx.Data["BrandCustomerOptions"] = customers
	ctx.Data["BrandProducts"] = products
	ctx.Data["BrandProductTotal"] = productTotal
	ctx.Data["RelationTypeLabels"] = relationTypeLabels()
	ctx.Data["BrandRelationTypes"] = odm_model.CustomerBrandRelationTypes
	ctx.Data["CustomerRelationCount"] = len(relations)
	ctx.Data["CustomerCounts"] = map[int64]int64{brand.ID: int64(len(relations))}
	ctx.Data["CanManageBrand"] = odm_service.CanManageBrand(ctx.Doer)
	ctx.Data["CanManageBrandRelation"] = odm_service.CanManageCustomerTeam(ctx.Doer)
	if !loadDictBundle(ctx) {
		return
	}
	ctx.Data["ProductCategoryText"] = odm_model.MultiValueDisplay(dictLabelOf(ctx, odm_model.DictProductCategory), brand.ProductCategories)
	ctx.Data["TargetConsumerText"] = odm_model.MultiValueDisplay(dictLabelOf(ctx, odm_model.DictTargetConsumer), brand.TargetConsumers)
	ctx.Data["TargetMarketText"] = odm_model.MultiValueDisplay(dictLabelOf(ctx, odm_model.DictTargetMarket), brand.TargetMarkets)
	ctx.Data["SalesChannelText"] = odm_model.MultiValueDisplay(dictLabelOf(ctx, odm_model.DictSalesChannel), brand.SalesChannels)
	ctx.HTML(http.StatusOK, tplBrandDetail)
}

func dictLabelOf(ctx *context.Context, dictType string) map[string]string {
	labels, _ := ctx.Data["DictLabels"].(map[string]map[string]string)
	return labels[dictType]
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
		ctx.Redirect(setting.AppSubURL + "/odm/customers")
		return
	}
	brand, ok := loadBrandForView(ctx)
	if !ok {
		return
	}
	renderBrandEditPage(ctx, tplBrandEdit, brand, brandInputFromModel(brand), "")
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
			ctx.Redirect(setting.AppSubURL + "/odm/customers")
			return
		}
		renderBrandEditPage(ctx, tplBrandEdit, brand, input, err.Error())
		return
	}
	ctx.Flash.Success("品牌已更新")
	ctx.Redirect(setting.AppSubURL + "/odm/brands/" + strconv.FormatInt(brand.ID, 10))
}

// CustomerBrandCreate adds a brand from the customer detail page.
func CustomerBrandCreate(ctx *context.Context) {
	customerID := ctx.PathParamInt64("id")
	if customerID <= 0 {
		ctx.NotFound()
		return
	}
	input := readBrandInput(ctx)
	input.CustomerID = customerID
	brand, err := odm_service.CreateBrand(ctx, ctx.Doer, input)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/odm/customers/" + strconv.FormatInt(customerID, 10))
		return
	}
	reportApprovalStatus(ctx, "品牌「"+brand.BrandName+"」已新增", brand.IsApproved)
	ctx.Redirect(setting.AppSubURL + "/odm/customers/" + strconv.FormatInt(customerID, 10))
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
			"code":        brand.BrandCode,
			"customer_id": brand.CustomerID,
			"status":      brand.Status,
			"approved":    brand.IsApproved,
		},
	})
}

func AdminBrandNew(ctx *context.Context) {
	ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	renderBrandEditPage(ctx, tplAdminBrandEdit, nil, odm_service.BrandInput{Status: odm_model.BrandStatusEnabled}, "")
}

func AdminBrandCreate(ctx *context.Context) {
	input := readBrandInput(ctx)
	brand, err := odm_service.CreateBrand(ctx, ctx.Doer, input)
	if err != nil {
		renderAdminBrandError(ctx, input, err)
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
	renderBrandEditPage(ctx, tplAdminBrandEdit, brand, brandInputFromModel(brand), "")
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

// --- Brand customer relations -------------------------------------------------

// BrandCustomerRelationCreate attaches a customer to the brand from its detail page.
func BrandCustomerRelationCreate(ctx *context.Context) {
	brandID := ctx.PathParamInt64("id")
	_, err := odm_service.CreateCustomerBrandRelation(ctx, ctx.Doer, odm_service.CustomerBrandRelationInput{
		CustomerID:   ctx.FormInt64("customer_id"),
		BrandID:      brandID,
		RelationType: ctx.FormTrim("relation_type"),
		Region:       ctx.FormTrim("region"),
		Remark:       ctx.FormTrim("remark"),
		Status:       ctx.FormTrim("status"),
	})
	finishBrandRelationFromBrand(ctx, brandID, err, "关联客户已新增")
}

func BrandCustomerRelationUpdate(ctx *context.Context) {
	brandID := ctx.PathParamInt64("id")
	err := odm_service.UpdateCustomerBrandRelation(ctx, ctx.Doer, ctx.PathParamInt64("relationID"), odm_service.CustomerBrandRelationInput{
		CustomerID:   ctx.FormInt64("customer_id"),
		BrandID:      brandID,
		RelationType: ctx.FormTrim("relation_type"),
		Region:       ctx.FormTrim("region"),
		Remark:       ctx.FormTrim("remark"),
		Status:       ctx.FormTrim("status"),
	})
	finishBrandRelationFromBrand(ctx, brandID, err, "关联客户已更新")
}

func BrandCustomerRelationStatus(ctx *context.Context) {
	brandID := ctx.PathParamInt64("id")
	err := odm_service.SetCustomerBrandRelationStatus(ctx, ctx.Doer, ctx.PathParamInt64("relationID"), ctx.FormTrim("status"))
	finishBrandRelationFromBrand(ctx, brandID, err, "关联客户状态已更新")
}

func BrandCustomerRelationDelete(ctx *context.Context) {
	brandID := ctx.PathParamInt64("id")
	err := odm_service.RemoveCustomerBrandRelation(ctx, ctx.Doer, ctx.PathParamInt64("relationID"))
	finishBrandRelationFromBrand(ctx, brandID, err, "关联客户已删除")
}

func finishBrandRelationFromBrand(ctx *context.Context, brandID int64, err error, success string) {
	if brandID <= 0 {
		brandID = ctx.PathParamInt64("id")
	}
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success(success)
	}
	ctx.Redirect(setting.AppSubURL + "/odm/brands/" + strconv.FormatInt(brandID, 10))
}

func renderAdminBrandError(ctx *context.Context, input odm_service.BrandInput, err error) {
	ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	renderBrandEditPage(ctx, tplAdminBrandEdit, nil, input, err.Error())
}

func renderBrandEditPage(ctx *context.Context, tpl templates.TplName, brand *odm_model.Brand, input odm_service.BrandInput, errorMsg string) {
	ctx.Data["Brand"], ctx.Data["BrandForm"], ctx.Data["ErrorMsg"] = brand, input, errorMsg
	ctx.Data["PageIsODMBrands"] = true
	if tpl == tplAdminBrandEdit {
		ctx.Data["Title"], ctx.Data["PageIsAdminODMBrands"] = "维护品牌", true
	} else {
		ctx.Data["Title"] = "维护品牌"
	}
	if brand != nil {
		ctx.Data["Title"] = "维护品牌 · " + brand.BrandName
	} else {
		ctx.Data["Title"] = "新增品牌"
	}
	if !loadBrandCustomers(ctx, input.CustomerID) {
		return
	}
	if !loadDictBundle(ctx) {
		return
	}
	selectionOf := func(raw string) map[string]bool {
		selected := make(map[string]bool)
		for _, key := range odm_model.SplitMultiValue(raw) {
			selected[key] = true
		}
		return selected
	}
	ctx.Data["SelectedProductCategories"] = selectionOf(input.ProductCategories)
	ctx.Data["SelectedTargetConsumers"] = selectionOf(input.TargetConsumers)
	ctx.Data["SelectedTargetMarkets"] = selectionOf(input.TargetMarkets)
	ctx.Data["SelectedSalesChannels"] = selectionOf(input.SalesChannels)
	ctx.HTML(http.StatusOK, tpl)
}
