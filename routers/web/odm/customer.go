// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/optional"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplAdminCustomerList    templates.TplName = "admin/odm/customer_list"
	tplAdminCustomerEdit    templates.TplName = "admin/odm/customer_edit"
	tplCustomerList         templates.TplName = "odm/customer_list"
	tplCustomerDetail       templates.TplName = "odm/customer_detail"
	tplCustomerImport       templates.TplName = "odm/customer_import"
	tplCustomerImportReview templates.TplName = "odm/customer_import_preview"
	tplCustomerImportResult templates.TplName = "odm/customer_import_result"
)

// customerImportMaxFileSize bounds the upload; the parser has its own row limit.
const customerImportMaxFileSize = 10 << 20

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
	filters := customerFiltersFromForm(ctx)

	customers, total, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{
		Keyword:       keyword,
		Status:        status,
		CustomerType:  filters.Values["customer_type"],
		CustomerLevel: filters.Values["customer_level"],
		Industry:      filters.Values["industry"],
		Source:        filters.Values["source"],
		SalesRegion:   filters.Values["sales_region"],
		OwnerID:       filters.OwnerID,
		Page:          page,
		PageSize:      pageSize,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "客户管理"
	ctx.Data["PageIsODMCustomers"] = true
	ctx.Data["Customers"] = customers
	ctx.Data["Keyword"] = keyword
	ctx.Data["Status"] = status
	ctx.Data["Filters"] = filters.Values
	ctx.Data["Total"] = total
	ctx.Data["PageIsAdminODMCustomers"] = true
	ownerNames, err := loadCustomerOwnerNames(ctx, customers)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["OwnerNames"] = ownerNames
	ctx.Data["DictTitle"] = "客户类型"
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()
	if !loadDictBundle(ctx) {
		return
	}
	ctx.HTML(http.StatusOK, tplAdminCustomerList)
}

func CustomerNew(ctx *context.Context) {
	if !loadCustomerUsers(ctx, 0) {
		return
	}
	ctx.Data["CustomerForm"] = odm_service.CustomerInput{Status: "enabled"}
	ctx.Data["Title"] = "新增客户"
	ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	ctx.Data["PageIsODMCustomers"] = true
	ctx.Data["PageIsAdminODMCustomers"] = true
	if !loadCustomerFormOptions(ctx, nil) {
		return
	}
	ctx.HTML(http.StatusOK, tplAdminCustomerEdit)
}

func CustomerEdit(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	customer, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	ctx.Data["Title"] = "编辑客户"
	ctx.Data["PageIsODMCustomers"] = true
	ctx.Data["Customer"] = customer
	ctx.Data["CustomerForm"] = customerInputFromModel(customer)
	ctx.Data["PageIsAdminODMCustomers"] = true
	ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	if !loadCustomerUsers(ctx, customer.OwnerID) {
		return
	}
	if !loadCustomerFormOptions(ctx, customer) {
		return
	}
	ctx.HTML(http.StatusOK, tplAdminCustomerEdit)
}

func CustomerCreate(ctx *context.Context) {
	input, err := readCustomerInput(ctx)
	if err != nil {
		renderCustomerInputError(ctx, nil, input, err)
		return
	}
	result, err := odm_service.CreateCustomer(ctx, ctx.Doer, input)
	if err != nil {
		renderCustomerInputError(ctx, nil, input, err)
		return
	}
	reportApprovalStatus(ctx, "客户「"+input.CustomerName+"」创建成功", result.Approved)
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/customers")
}

func CustomerUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	customer, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	input, err := readCustomerInput(ctx)
	if err != nil {
		renderCustomerInputError(ctx, customer, input, err)
		return
	}
	input.CustomerCode = customer.CustomerCode
	if err := odm_service.UpdateCustomer(ctx, ctx.Doer, id, input); err != nil {
		renderCustomerInputError(ctx, customer, input, err)
		return
	}
	ctx.Flash.Success("客户已更新")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/customers")
}

func CustomerUpdateStatus(ctx *context.Context) {
	err := odm_service.SetCustomerStatus(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.FormTrim("status"))
	if err != nil {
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
	if err := odm_service.RemoveCustomer(ctx, ctx.Doer, id); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/customers")
		return
	}
	ctx.Flash.Success("客户删除成功")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/customers")
}

// readCustomerInput reads every customer field. Money inputs are typed in 元
// and converted to 分 here, so a malformed amount is a field error instead of a
// silently truncated value.
func readCustomerInput(ctx *context.Context) (odm_service.CustomerInput, error) {
	ownerID := int64(0)
	if raw := ctx.FormTrim("owner_id"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			ownerID = -1 // Reject malformed IDs instead of silently clearing assignment.
		} else {
			ownerID = parsed
		}
	}
	parentID := int64(0)
	if raw := ctx.FormTrim("parent_id"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return odm_service.CustomerInput{}, fmt.Errorf("上级客户参数不正确")
		}
		parentID = parsed
	}

	input := odm_service.CustomerInput{
		CustomerCode:            ctx.FormTrim("customer_code"),
		CustomerName:            ctx.FormTrim("customer_name"),
		CustomerShortName:       ctx.FormTrim("customer_short_name"),
		Country:                 ctx.FormTrim("country"),
		Province:                ctx.FormTrim("province"),
		City:                    ctx.FormTrim("city"),
		Address:                 ctx.FormTrim("address"),
		Website:                 ctx.FormTrim("website"),
		ContactName:             ctx.FormTrim("contact_name"),
		ContactPhone:            ctx.FormTrim("contact_phone"),
		ContactEmail:            ctx.FormTrim("contact_email"),
		CustomerType:            ctx.FormTrim("customer_type"),
		CooperationStatus:       ctx.FormTrim("cooperation_status"),
		Market:                  ctx.FormTrim("market"),
		Scale:                   ctx.FormTrim("scale"),
		CustomerNature:          ctx.FormTrim("customer_nature"),
		Industry:                ctx.FormTrim("industry"),
		CustomerLevel:           ctx.FormTrim("customer_level"),
		EnterpriseScale:         ctx.FormTrim("enterprise_scale"),
		Source:                  ctx.FormTrim("source"),
		SalesRegion:             ctx.FormTrim("sales_region"),
		MajorSuppliers:          ctx.FormTrim("major_suppliers"),
		MajorPurchaseCategories: ctx.FormString("major_purchase_categories"),
		OwnerID:                 ownerID,
		ParentID:                parentID,
		Status:                  ctx.FormTrim("status"),
		Remark:                  ctx.FormTrim("remark"),
		SubmitToken:             ctx.FormString("submit_token"),
	}
	var err error
	if input.AnnualRevenueFen, err = odm_service.YuanToFen(ctx.FormTrim("annual_revenue")); err != nil {
		return input, fmt.Errorf("年营业额：%w", err)
	}
	if input.AnnualPurchaseAmountFen, err = odm_service.YuanToFen(ctx.FormTrim("annual_purchase_amount")); err != nil {
		return input, fmt.Errorf("年采购金额：%w", err)
	}
	for field, target := range map[string]*int64{
		"employee_count":           &input.EmployeeCount,
		"annual_purchase_quantity": &input.AnnualPurchaseQuantity,
		"cooperation_years":        &input.CooperationYears,
	} {
		value, parseErr := parseCustomerCount(ctx.FormTrim(field))
		if parseErr != nil {
			return input, fmt.Errorf("%s：%w", customerCountLabel(field), parseErr)
		}
		*target = value
	}
	input.MajorPurchaseCategories = strings.Join(ctx.Req.Form["major_purchase_categories"], ",")
	return input, nil
}

func customerCountLabel(field string) string {
	switch field {
	case "employee_count":
		return "员工人数"
	case "annual_purchase_quantity":
		return "年采购数量"
	default:
		return "合作年限"
	}
}

func parseCustomerCount(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.ParseInt(strings.ReplaceAll(raw, ",", ""), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("「%s」不是有效整数", raw)
	}
	if value < 0 {
		return 0, fmt.Errorf("不能为负数")
	}
	return value, nil
}

// customerInputFromModel renders a stored customer into the form, converting the
// stored 分 back to 元.
func customerInputFromModel(customer *odm_model.Customer) odm_service.CustomerInput {
	if customer == nil {
		return odm_service.CustomerInput{Status: "enabled"}
	}
	return odm_service.CustomerInput{
		CustomerCode:            customer.CustomerCode,
		CustomerName:            customer.CustomerName,
		CustomerShortName:       customer.CustomerShortName,
		Country:                 customer.Country,
		Province:                customer.Province,
		City:                    customer.City,
		Address:                 customer.Address,
		Website:                 customer.Website,
		ContactName:             customer.ContactName,
		ContactPhone:            customer.ContactPhone,
		ContactEmail:            customer.ContactEmail,
		CustomerType:            customer.CustomerType,
		CooperationStatus:       customer.CooperationStatus,
		Market:                  customer.Market,
		Scale:                   customer.Scale,
		CustomerNature:          customer.CustomerNature,
		Industry:                customer.Industry,
		CustomerLevel:           customer.CustomerLevel,
		EnterpriseScale:         customer.EnterpriseScale,
		Source:                  customer.Source,
		SalesRegion:             customer.SalesRegion,
		AnnualRevenueFen:        customer.AnnualRevenueFen,
		EmployeeCount:           customer.EmployeeCount,
		AnnualPurchaseAmountFen: customer.AnnualPurchaseAmountFen,
		AnnualPurchaseQuantity:  customer.AnnualPurchaseQuantity,
		CooperationYears:        customer.CooperationYears,
		MajorSuppliers:          customer.MajorSuppliers,
		MajorPurchaseCategories: customer.MajorPurchaseCategories,
		OwnerID:                 customer.OwnerID,
		ParentID:                customer.ParentID,
		Status:                  customer.Status,
		Remark:                  customer.Remark,
	}
}

// customerFilterValues carries the list filters so the template can keep the
// selected options after a submit.
type customerFilterValues struct {
	Values  map[string]string
	OwnerID int64
}

func customerFiltersFromForm(ctx *context.Context) customerFilterValues {
	filters := customerFilterValues{Values: map[string]string{
		"customer_type":  ctx.FormTrim("customer_type"),
		"customer_level": ctx.FormTrim("customer_level"),
		"industry":       ctx.FormTrim("industry"),
		"source":         ctx.FormTrim("source"),
		"sales_region":   ctx.FormTrim("sales_region"),
	}}
	if raw := ctx.FormTrim("owner_id"); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
			filters.OwnerID = parsed
		}
	}
	return filters
}

// loadCustomerOwnerNames resolves the owner display names of one page of
// customers in a single query, so the list does not need a lookup per row.
func loadCustomerOwnerNames(ctx *context.Context, customers []*odm_model.Customer) (map[int64]string, error) {
	names := make(map[int64]string, len(customers))
	ids := make([]int64, 0, len(customers))
	seen := make(map[int64]bool, len(customers))
	for _, customer := range customers {
		if customer.OwnerID <= 0 || seen[customer.OwnerID] {
			continue
		}
		seen[customer.OwnerID] = true
		ids = append(ids, customer.OwnerID)
	}
	if len(ids) == 0 {
		return names, nil
	}
	users, err := user_model.GetUsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, user := range users {
		names[user.ID] = user.Name
	}
	return names, nil
}

// FrontCustomerList is the signed-in customer library list.
func FrontCustomerList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	pageSize := 20
	keyword := ctx.FormTrim("q")
	filters := customerFiltersFromForm(ctx)

	customers, total, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{
		Keyword:       keyword,
		Status:        "enabled",
		CustomerType:  filters.Values["customer_type"],
		CustomerLevel: filters.Values["customer_level"],
		Industry:      filters.Values["industry"],
		Source:        filters.Values["source"],
		SalesRegion:   filters.Values["sales_region"],
		OwnerID:       filters.OwnerID,
		Page:          page,
		PageSize:      pageSize,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "客户库"
	ctx.Data["PageIsODMCustomers"] = true
	ctx.Data["Customers"] = customers
	ctx.Data["Keyword"] = keyword
	ctx.Data["Filters"] = filters.Values
	ctx.Data["Total"] = total
	ctx.Data["CanImportCustomers"] = odm_service.CanImportCustomers(ctx.Doer)
	ownerNames, err := loadCustomerOwnerNames(ctx, customers)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["OwnerNames"] = ownerNames
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()
	if !loadDictBundle(ctx) {
		return
	}
	ctx.HTML(http.StatusOK, tplCustomerList)
}

// FrontCustomerDetail shows one customer, its brand relations and the projects
// that use it.
func FrontCustomerDetail(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	customer, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}

	projects, err := odm_service.ListCustomerProjects(ctx, customer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	requirements, _, err := odm_service.ListProjectRequirementsForUser(ctx, ctx.Doer, odm_model.RequirementListOptions{CustomerID: customer.ID, Page: 1, PageSize: 20})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	leads, _, err := odm_service.ListLeadsForUser(ctx, ctx.Doer, odm_model.LeadListOptions{CustomerID: customer.ID, Page: 1, PageSize: 20})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = customer.CustomerName
	ctx.Data["PageIsODMCustomers"] = true
	ctx.Data["Customer"] = customer
	ctx.Data["Projects"] = projects
	ctx.Data["Requirements"] = requirements
	ctx.Data["Leads"] = odm_service.DecorateLeads(ctx, ctx.Doer, leads)
	team, err := odm_service.GetCustomerTeamDisplay(ctx, customer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["CustomerTeam"] = team
	relations, err := odm_service.ListCustomerBrandRelations(ctx, ctx.Doer, customer.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["CustomerBrandRelations"] = relations
	ctx.Data["BrandRelationTypes"] = odm_model.CustomerBrandRelationTypes
	ctx.Data["RelationTypeLabels"] = relationTypeLabels()
	parentName := ""
	if customer.ParentID > 0 {
		if parent, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, customer.ParentID); err == nil {
			parentName = parent.CustomerName
		}
	}
	ctx.Data["CustomerParentName"] = parentName
	if customer.AnnualRevenueFen > 0 {
		ctx.Data["AnnualRevenueText"] = odm_service.FormatFen(customer.AnnualRevenueFen) + " 元"
	} else {
		ctx.Data["AnnualRevenueText"] = ""
	}
	if customer.AnnualPurchaseAmountFen > 0 {
		ctx.Data["AnnualPurchaseAmountText"] = odm_service.FormatFen(customer.AnnualPurchaseAmountFen) + " 元"
	} else {
		ctx.Data["AnnualPurchaseAmountText"] = ""
	}
	if !loadDictBundle(ctx) {
		return
	}
	ctx.Data["MajorPurchaseCategoryText"] = odm_model.MultiValueDisplay(dictLabelOf(ctx, odm_model.DictProductCategory), customer.MajorPurchaseCategories)
	canManage := odm_service.CanManageCustomerTeam(ctx.Doer)
	ctx.Data["CanManageCustomerTeam"] = canManage
	ctx.Data["CanManageBrandRelation"] = canManage
	ctx.Data["CanCreateBrand"] = odm_service.CanCreateBrand(ctx.Doer)
	ctx.Data["CanManageBrand"] = odm_service.CanManageBrand(ctx.Doer)
	ctx.Data["BrandOptions"], err = odm_service.ListBrandOptions(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if canManage {
		if !loadCustomerUsers(ctx, customer.OwnerID) {
			return
		}
		members := make(map[int64]bool, len(team.Members))
		for _, member := range team.Members {
			members[member.UserID] = true
		}
		candidates := make([]*user_model.User, 0)
		for _, user := range ctx.Data["CustomerUsers"].([]*user_model.User) {
			if !members[user.ID] {
				candidates = append(candidates, user)
			}
		}
		ctx.Data["CustomerMemberCandidates"] = candidates
	}
	ctx.HTML(http.StatusOK, tplCustomerDetail)
}

func CustomerOwnerUpdate(ctx *context.Context) {
	ownerID, err := strconv.ParseInt(ctx.FormTrim("owner_id"), 10, 64)
	if err != nil {
		ownerID = -1
	}
	err = odm_service.SetCustomerOwner(ctx, ctx.Doer, ctx.PathParamInt64("id"), ownerID)
	finishCustomerTeamAction(ctx, err, "客户负责人已更新")
}

func CustomerTeamMemberAdd(ctx *context.Context) {
	userID, err := strconv.ParseInt(ctx.FormTrim("user_id"), 10, 64)
	if err != nil {
		userID = 0
	}
	err = odm_service.AddCustomerTeamMember(ctx, ctx.Doer, ctx.PathParamInt64("id"), userID)
	finishCustomerTeamAction(ctx, err, "客户团队成员已添加")
}

func CustomerTeamMemberRemove(ctx *context.Context) {
	err := odm_service.RemoveCustomerTeamMember(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.PathParamInt64("user_id"))
	finishCustomerTeamAction(ctx, err, "已从客户团队移除该成员")
}

func finishCustomerTeamAction(ctx *context.Context, err error, success string) {
	if errors.Is(err, odm_service.ErrCustomerTeamPermission) {
		ctx.Status(http.StatusForbidden)
		return
	}
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success(success)
	}
	ctx.Redirect(setting.AppSubURL + fmt.Sprintf("/odm/customers/%d", ctx.PathParamInt64("id")))
}

// CustomerSearchCandidates returns enabled customers for the project-create search box.
func CustomerSearchCandidates(ctx *context.Context) {
	keyword := ctx.FormTrim("q")
	customers, _, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{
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

// --- Customer brand relations -------------------------------------------------

// CustomerBrandRelationCreate adds a relation from the customer detail card.
func CustomerBrandRelationCreate(ctx *context.Context) {
	customerID := ctx.PathParamInt64("id")
	_, err := odm_service.CreateCustomerBrandRelation(ctx, ctx.Doer, odm_service.CustomerBrandRelationInput{
		CustomerID:   customerID,
		BrandID:      ctx.FormInt64("brand_id"),
		RelationType: ctx.FormTrim("relation_type"),
		Region:       ctx.FormTrim("region"),
		Remark:       ctx.FormTrim("remark"),
		Status:       ctx.FormTrim("status"),
	})
	finishBrandRelationAction(ctx, customerID, err, "品牌合作关系已新增")
}

// CustomerBrandRelationUpdate edits type, region and remark of a relation.
func CustomerBrandRelationUpdate(ctx *context.Context) {
	customerID := ctx.PathParamInt64("id")
	relationID := ctx.PathParamInt64("relationID")
	if relationID <= 0 {
		ctx.NotFound()
		return
	}
	err := odm_service.UpdateCustomerBrandRelation(ctx, ctx.Doer, relationID, odm_service.CustomerBrandRelationInput{
		CustomerID:   customerID,
		BrandID:      ctx.FormInt64("brand_id"),
		RelationType: ctx.FormTrim("relation_type"),
		Region:       ctx.FormTrim("region"),
		Remark:       ctx.FormTrim("remark"),
		Status:       ctx.FormTrim("status"),
	})
	finishBrandRelationAction(ctx, customerID, err, "品牌合作关系已更新")
}

// CustomerBrandRelationStatus enables or disables one relation.
func CustomerBrandRelationStatus(ctx *context.Context) {
	customerID := ctx.PathParamInt64("id")
	err := odm_service.SetCustomerBrandRelationStatus(ctx, ctx.Doer, ctx.PathParamInt64("relationID"), ctx.FormTrim("status"))
	finishBrandRelationAction(ctx, customerID, err, "品牌合作关系状态已更新")
}

// CustomerBrandRelationDelete removes a relation; the brand itself stays.
func CustomerBrandRelationDelete(ctx *context.Context) {
	customerID := ctx.PathParamInt64("id")
	err := odm_service.RemoveCustomerBrandRelation(ctx, ctx.Doer, ctx.PathParamInt64("relationID"))
	finishBrandRelationAction(ctx, customerID, err, "品牌合作关系已删除")
}

func finishBrandRelationAction(ctx *context.Context, customerID int64, err error, success string) {
	if customerID <= 0 {
		customerID = ctx.PathParamInt64("id")
	}
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success(success)
	}
	ctx.Redirect(setting.AppSubURL + fmt.Sprintf("/odm/customers/%d", customerID))
}

func relationTypeLabels() map[string]string {
	labels := make(map[string]string, len(odm_model.CustomerBrandRelationTypes))
	for _, item := range odm_model.CustomerBrandRelationTypes {
		labels[item.Type] = item.Label
	}
	return labels
}

// --- Customer import ---------------------------------------------------------

// CustomerImportPage shows the upload form and the recent import batches.
func CustomerImportPage(ctx *context.Context) {
	if !odm_service.CanImportCustomers(ctx.Doer) {
		ctx.Flash.Error(odm_service.ErrCustomerImportPermission.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/odm/customers")
		return
	}
	batches, err := odm_service.ListCustomerImportHistory(ctx, ctx.Doer, 20)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "导入客户"
	ctx.Data["PageIsODMCustomers"] = true
	ctx.Data["Batches"] = batches
	ctx.Data["Fields"] = odm_service.CustomerImportFields
	ctx.Data["MaxFileSizeMB"] = customerImportMaxFileSize >> 20
	ctx.HTML(http.StatusOK, tplCustomerImport)
}

// CustomerImportUpload stores the file and its parsed rows, then opens the
// preview. No customer is written here.
func CustomerImportUpload(ctx *context.Context) {
	if !odm_service.CanImportCustomers(ctx.Doer) {
		ctx.Flash.Error(odm_service.ErrCustomerImportPermission.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/odm/customers")
		return
	}
	file, header, err := ctx.Req.FormFile("file")
	if err != nil {
		ctx.Flash.Error("请选择要导入的 CSV 或 Excel 文件", true)
		ctx.Redirect(setting.AppSubURL + "/odm/customers/import")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, customerImportMaxFileSize+1))
	if err != nil {
		ctx.Flash.Error("读取上传文件失败", true)
		ctx.Redirect(setting.AppSubURL + "/odm/customers/import")
		return
	}
	if len(data) > customerImportMaxFileSize {
		ctx.Flash.Error(fmt.Sprintf("文件不能超过 %d MB", customerImportMaxFileSize>>20), true)
		ctx.Redirect(setting.AppSubURL + "/odm/customers/import")
		return
	}
	batch, err := odm_service.StartCustomerImport(ctx, ctx.Doer, header.Filename, data)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/odm/customers/import")
		return
	}
	ctx.Redirect(setting.AppSubURL + "/odm/customers/import/" + batch.BatchNo)
}

// CustomerImportPreviewPage shows the parsed rows, the column mapping and the
// duplicate decisions. The execute button is the only way to write.
func CustomerImportPreviewPage(ctx *context.Context) {
	preview, ok := loadCustomerImportPreview(ctx)
	if !ok {
		return
	}
	ctx.Data["Title"] = "预览导入"
	ctx.Data["PageIsODMCustomers"] = true
	ctx.Data["Preview"] = preview
	ctx.Data["ShowResult"] = false
	ctx.HTML(http.StatusOK, tplCustomerImportReview)
}

// CustomerImportMappingSave re-runs the preview with the confirmed mapping and
// owner choices. It never writes customers.
func CustomerImportMappingSave(ctx *context.Context) {
	preview, ok := loadCustomerImportPreview(ctx)
	if !ok {
		return
	}
	// The import mapping is built from this batch's own header list, so two
	// columns cannot be swapped silently by a stale form.
	mapping := make(map[string]string, len(preview.Headers))
	for index, header := range preview.Headers {
		if field := ctx.FormTrim(fmt.Sprintf("col_%d", index)); field != "" {
			mapping[header] = field
		}
	}
	ownerMap := make(map[string]int64, len(preview.Owners))
	for index, owner := range preview.Owners {
		ownerMap[owner.Name] = ctx.FormInt64(fmt.Sprintf("owner_%d", index))
	}
	updated, err := odm_service.SaveCustomerImportMapping(ctx, ctx.Doer, preview.Batch.BatchNo, mapping, ownerMap)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/odm/customers/import/" + preview.Batch.BatchNo)
		return
	}
	ctx.Flash.Success("字段匹配已保存，请再次确认预览结果")
	ctx.Data["Title"] = "预览导入"
	ctx.Data["PageIsODMCustomers"] = true
	ctx.Data["Preview"] = updated
	ctx.Data["ShowResult"] = false
	ctx.HTML(http.StatusOK, tplCustomerImportReview)
}

// CustomerImportExecute writes the confirmed preview in one transaction.
func CustomerImportExecute(ctx *context.Context) {
	batchNo := ctx.PathParam("batchNo")
	result, err := odm_service.ExecuteCustomerImport(ctx, ctx.Doer, batchNo)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/odm/customers/import/" + batchNo)
		return
	}
	ctx.Flash.Success(fmt.Sprintf("导入完成：新增 %d，跳过 %d，失败 %d", result.Batch.CreateCount, result.Batch.SkipCount, result.Batch.FailCount))
	ctx.Redirect(setting.AppSubURL + "/odm/customers/import/" + batchNo + "/result")
}

// CustomerImportResultPage shows the stored per-row results of a finished batch.
func CustomerImportResultPage(ctx *context.Context) {
	batch, err := odm_service.GetCustomerImportBatchForUser(ctx, ctx.Doer, ctx.PathParam("batchNo"))
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/odm/customers/import")
		return
	}
	result, err := odm_service.ListCustomerImportResultRows(ctx, batch)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "导入结果"
	ctx.Data["PageIsODMCustomers"] = true
	ctx.Data["Batch"] = batch
	ctx.Data["Rows"] = result
	ctx.HTML(http.StatusOK, tplCustomerImportResult)
}

func loadCustomerImportPreview(ctx *context.Context) (*odm_service.CustomerImportPreview, bool) {
	preview, err := odm_service.GetCustomerImportPreview(ctx, ctx.Doer, ctx.PathParam("batchNo"))
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/odm/customers/import")
		return nil, false
	}
	return preview, true
}

func renderCustomerInputError(ctx *context.Context, original *odm_model.Customer, input odm_service.CustomerInput, inputErr error) {
	ctx.Data["Title"], ctx.Data["PageIsAdminODMCustomers"] = "维护客户", true
	ctx.Data["Customer"], ctx.Data["CustomerForm"] = original, input
	if original != nil {
		input.CustomerCode = original.CustomerCode
		ctx.Data["CustomerForm"] = input
	}
	ctx.Data["ErrorMsg"] = inputErr.Error()
	if !loadCustomerUsers(ctx, input.OwnerID) {
		return
	}
	if !loadCustomerFormOptions(ctx, original) {
		return
	}
	ctx.HTML(http.StatusOK, tplAdminCustomerEdit)
}

// loadCustomerFormOptions supplies the dictionary options and the parent
// customer selector of the admin edit form.
func loadCustomerFormOptions(ctx *context.Context, current *odm_model.Customer) bool {
	if !loadDictBundle(ctx) {
		return false
	}
	customers, _, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{
		Page: 1, PageSize: 1000,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	parents := make([]*odm_model.Customer, 0, len(customers))
	for _, candidate := range customers {
		if current != nil && candidate.ID == current.ID {
			continue
		}
		parents = append(parents, candidate)
	}
	ctx.Data["ParentCustomers"] = parents
	if form, ok := ctx.Data["CustomerForm"].(odm_service.CustomerInput); ok {
		ctx.Data["AnnualRevenue"] = odm_service.FenToYuan(form.AnnualRevenueFen)
		ctx.Data["AnnualPurchaseAmount"] = odm_service.FenToYuan(form.AnnualPurchaseAmountFen)
		selected := make(map[string]bool)
		for _, key := range odm_model.SplitMultiValue(form.MajorPurchaseCategories) {
			selected[key] = true
		}
		ctx.Data["SelectedPurchaseCategories"] = selected
	}
	return true
}

// Reuse the system user search and standard searchable dropdown. Inactive,
// prohibited and non-person accounts are not assignable; services revalidate.
func loadCustomerUsers(ctx *context.Context, selectedOwnerID int64) bool {
	users, _, err := user_model.SearchUsers(ctx, user_model.SearchUserOptions{
		ListOptions:     db.ListOptions{Page: 0},
		Types:           []user_model.UserType{user_model.UserTypeIndividual},
		Actor:           ctx.Doer,
		IsActive:        optional.Some(true),
		IsProhibitLogin: optional.Some(false),
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	ctx.Data["CustomerUsers"] = users
	available := selectedOwnerID == 0
	for _, user := range users {
		available = available || user.ID == selectedOwnerID
	}
	ctx.Data["CustomerOwnerUnavailable"] = !available
	return true
}
