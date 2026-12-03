// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"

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
	tplCustomerForm   templates.TplName = "odm/customer_form"
	tplCustomerList   templates.TplName = "odm/customer_list"
	tplCustomerDetail templates.TplName = "odm/customer_detail"
)

func CustomerNew(ctx *context.Context) {
	if !loadCustomerFormChoices(ctx) || !loadCustomerUsers(ctx, 0) {
		return
	}
	ctx.Data["CustomerForm"] = odm_service.CustomerInput{Status: "enabled"}
	ctx.Data["Title"] = "新增客户"
	ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	ctx.Data["PageIsODMCustomers"] = true
	ctx.HTML(http.StatusOK, tplCustomerForm)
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
	ctx.Data["CustomerForm"] = customer
	if !loadCustomerFormChoices(ctx) || !loadCustomerUsers(ctx, customer.OwnerID) {
		return
	}
	ctx.HTML(http.StatusOK, tplCustomerForm)
}

func CustomerCreate(ctx *context.Context) {
	input := readCustomerInput(ctx)
	// Enabling or disabling is a separate operation with its own permission.
	input.Status = "enabled"
	result, err := odm_service.CreateCustomer(ctx, ctx.Doer, input)
	if err != nil {
		renderCustomerInputError(ctx, nil, input, err)
		return
	}
	reportApprovalResult(ctx, "客户创建成功", result)
	ctx.Redirect(setting.AppSubURL + "/odm/customers")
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
	input := readCustomerInput(ctx)
	// The edit form never changes the status; that needs odm:customer:status.
	input.Status = customer.Status
	if err := odm_service.UpdateCustomer(ctx, ctx.Doer, id, input); err != nil {
		renderCustomerInputError(ctx, customer, input, err)
		return
	}
	ctx.Flash.Success("客户更新成功")
	ctx.Redirect(customerDetailURL(id))
}

func customerDetailURL(id int64) string {
	return setting.AppSubURL + "/odm/customers/" + strconv.FormatInt(id, 10)
}

// CustomerUpdateStatus enables or disables one customer the caller may read.
func CustomerUpdateStatus(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	if _, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, id); err != nil {
		ctx.NotFound()
		return
	}
	if err := odm_service.SetCustomerStatus(ctx, id, ctx.FormTrim("status")); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(customerDetailURL(id))
		return
	}
	ctx.Flash.Success("客户状态更新成功")
	ctx.Redirect(customerDetailURL(id))
}

// CustomerDelete removes one customer the caller may read; the service refuses
// a customer that opportunities or work items still reference.
func CustomerDelete(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	if _, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, id); err != nil {
		ctx.NotFound()
		return
	}
	if err := odm_service.RemoveCustomer(ctx, ctx.Doer, id); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(customerDetailURL(id))
		return
	}
	ctx.Flash.Success("客户删除成功")
	ctx.Redirect(setting.AppSubURL + "/odm/customers")
}

func readCustomerInput(ctx *context.Context) odm_service.CustomerInput {
	ownerID := int64(0)
	if raw := ctx.FormTrim("owner_id"); raw != "" {
		var err error
		ownerID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil {
			ownerID = -1 // Reject malformed IDs instead of silently clearing assignment.
		}
	}
	return odm_service.CustomerInput{
		CustomerCode:      ctx.FormTrim("customer_code"),
		CustomerName:      ctx.FormTrim("customer_name"),
		Country:           ctx.FormTrim("country"),
		Address:           ctx.FormTrim("address"),
		OwnerID:           ownerID,
		Status:            ctx.FormTrim("status"),
		Remark:            ctx.FormTrim("remark"),
		CustomerType:      ctx.FormTrim("customer_type"),
		CooperationStatus: ctx.FormTrim("cooperation_status"),
		Market:            ctx.FormTrim("market"),
		Scale:             ctx.FormTrim("scale"),
		CustomerGroup:     ctx.FormTrim("customer_group"),
		CustomerGrade:     ctx.FormTrim("customer_grade"),
		CustomerSource:    ctx.FormTrim("customer_source"),
		CustomerNature:    ctx.FormTrim("customer_nature"),
		Industry:          ctx.FormTrim("industry"),
		Website:           ctx.FormTrim("website"),
		SubmitToken:       ctx.FormString("submit_token"),
	}
}

// FrontCustomerList is the signed-in customer library list.
func FrontCustomerList(ctx *context.Context) {
	page := listPageNum(ctx, "page")
	pageSize := resolveListPageSize(ctx, "customer")
	keyword := ctx.FormTrim("q")
	grid := customerGrid(ctx)

	customers, total, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{
		Keyword:  keyword,
		Page:     page,
		PageSize: pageSize,
		ListSpec: grid.Spec(),
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "客户库"
	ctx.Data["PageIsODMCustomers"] = true
	ctx.Data["Customers"] = customers
	ctx.Data["Keyword"] = keyword
	ctx.Data["Total"] = total
	publishListPager(ctx, "customer", total, page, pageSize)
	batch := publishListTools(ctx, "customer", "/odm/customers", customerBatchActions()...)
	publishListToolbar(ctx, customerToolbar, grid, batch)
	rememberListQuery(ctx, "/odm/customers", listReturnCookieCustomers)
	ctx.HTML(http.StatusOK, tplCustomerList)
}

// FrontCustomerDetail shows a customer's profile and related business records.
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
	assignListReturnURL(ctx, "/odm/customers", listReturnCookieCustomers)

	detailURL := customerDetailURL(id)
	tab := ctx.FormString("tab")
	// Previously shared pagination links used only the table's page parameter.
	if tab == "" {
		query := ctx.Req.URL.Query()
		for _, name := range []struct{ param, tab string }{
			{"brand_page", "brands"},
			{"project_page", "projects"},
			{"lead_page", "leads"},
			{"requirement_page", "requirements"},
		} {
			if query.Has(name.param) {
				query.Set("tab", name.tab)
				ctx.Redirect(detailURL + "?" + query.Encode())
				return
			}
		}
	}
	switch tab {
	case "brands", "projects", "leads", "requirements":
	default:
		tab = "profile"
	}

	projects, err := odm_service.ListCustomerProjects(ctx, customer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	// All grids of the page share one personal page size; each grid keeps its
	// own page parameter so paging one table leaves the others where they are.
	pageSize := resolveListPageSize(ctx, "customer_detail")
	requirementPage := listPageNum(ctx, "requirement_page")
	requirements, requirementTotal, err := odm_service.ListProjectRequirementsForUser(ctx, ctx.Doer, odm_model.RequirementListOptions{CustomerID: customer.ID, Page: requirementPage, PageSize: pageSize})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	leadPage := listPageNum(ctx, "lead_page")
	leads, leadTotal, err := odm_service.ListLeadsForUser(ctx, ctx.Doer, odm_model.LeadListOptions{CustomerID: customer.ID, Page: leadPage, PageSize: pageSize})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = customer.CustomerName
	ctx.Data["PageIsODMCustomers"] = true
	ctx.Data["CustomerDetailURL"] = detailURL
	ctx.Data["ActiveTab"] = tab
	ctx.Data["Customer"] = customer
	ctx.Data["Projects"], ctx.Data["ProjectPager"] = paginateList(ctx, "customer_detail", "project_page", projects)
	ctx.Data["Requirements"] = requirements
	ctx.Data["RequirementPager"] = newListPager(ctx, "customer_detail", "requirement_page", requirementTotal, requirementPage, pageSize)
	ctx.Data["Leads"] = odm_service.DecorateLeads(ctx, ctx.Doer, leads)
	ctx.Data["LeadPager"] = newListPager(ctx, "customer_detail", "lead_page", leadTotal, leadPage, pageSize)
	team, err := odm_service.GetCustomerTeamDisplay(ctx, customer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["CustomerTeam"] = team
	ctx.Data["TeamRows"], ctx.Data["TeamPager"] = paginateList(ctx, "customer_detail", "member_page", team.Members)
	brands, err := odm_service.ListCustomerBrands(ctx, customer.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["CustomerBrands"] = brands
	ctx.Data["BrandRows"], ctx.Data["BrandPager"] = paginateList(ctx, "customer_detail", "brand_page", brands)
	contacts, err := odm_service.ListCustomerContacts(ctx, customer.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["CustomerContacts"] = contacts
	ctx.Data["ContactRows"], ctx.Data["ContactPager"] = paginateList(ctx, "customer_detail", "contact_page", contacts)
	for _, contact := range contacts {
		if contact.IsPrimary {
			ctx.Data["CustomerPrimaryContact"] = contact
			break
		}
	}
	canManage := odm_service.CanManageCustomerTeam(ctx.Doer)
	ctx.Data["CanManageCustomerTeam"] = canManage
	ctx.Data["CanCreateBrand"] = odm_service.CanCreateBrand(ctx.Doer)
	ctx.Data["CanManageBrand"] = odm_service.CanManageBrand(ctx.Doer)
	if tab == "profile" && canManage && hasPerm(ctx, "odm:customer:team-manage") {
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

// CustomerOwnerUpdate is the owner change dialog of the customer detail page.
// keep_in_team is ticked by default; without it the previous owner leaves the
// customer team.
func CustomerOwnerUpdate(ctx *context.Context) {
	ownerID, err := strconv.ParseInt(ctx.FormTrim("owner_id"), 10, 64)
	if err != nil {
		ownerID = 0
	}
	err = odm_service.ChangeCustomerOwner(ctx, ctx.Doer, ctx.PathParamInt64("id"), ownerID, ctx.FormString("keep_in_team") != "")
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

func readCustomerContactInput(ctx *context.Context) odm_service.CustomerContactInput {
	return odm_service.CustomerContactInput{
		Name: ctx.FormTrim("name"), Email: ctx.FormTrim("email"), Phone: ctx.FormTrim("phone"),
		Title: ctx.FormTrim("title"), Remark: ctx.FormTrim("remark"), IsPrimary: ctx.FormString("is_primary") != "",
	}
}

// CustomerContactCreate, CustomerContactUpdate, CustomerContactSetPrimary and
// CustomerContactDelete maintain the contacts of a customer from the detail
// page. The routes hold odm:customer:contact-manage; the service checks the
// customer's data permission.
func CustomerContactCreate(ctx *context.Context) {
	_, err := odm_service.CreateCustomerContact(ctx, ctx.Doer, ctx.PathParamInt64("id"), readCustomerContactInput(ctx))
	finishCustomerContactAction(ctx, err, "客户联系人已添加")
}

func CustomerContactUpdate(ctx *context.Context) {
	err := odm_service.UpdateCustomerContact(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.PathParamInt64("contact_id"), readCustomerContactInput(ctx))
	finishCustomerContactAction(ctx, err, "客户联系人已更新")
}

func CustomerContactSetPrimary(ctx *context.Context) {
	err := odm_service.SetPrimaryCustomerContact(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.PathParamInt64("contact_id"))
	finishCustomerContactAction(ctx, err, "已设为主联系人")
}

func CustomerContactDelete(ctx *context.Context) {
	err := odm_service.DeleteCustomerContact(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.PathParamInt64("contact_id"))
	finishCustomerContactAction(ctx, err, "客户联系人已删除")
}

func finishCustomerContactAction(ctx *context.Context, err error, success string) {
	if errors.Is(err, odm_service.ErrCustomerContactPermission) {
		ctx.Status(http.StatusForbidden)
		return
	}
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success(success)
	}
	ctx.Redirect(customerDetailURL(ctx.PathParamInt64("id")))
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

func renderCustomerInputError(ctx *context.Context, original *odm_model.Customer, input odm_service.CustomerInput, inputErr error) {
	ctx.Data["Title"] = "维护客户"
	ctx.Data["Customer"], ctx.Data["CustomerForm"] = original, input
	if original != nil {
		input.CustomerCode = original.CustomerCode
		input.OwnerID = original.OwnerID
		ctx.Data["CustomerForm"] = input
	}
	ctx.Data["ErrorMsg"] = inputErr.Error()
	if original == nil {
		ctx.Data["ApprovalSubmitToken"] = input.SubmitToken
	}
	if !loadCustomerFormChoices(ctx) || !loadCustomerUsers(ctx, input.OwnerID) {
		return
	}
	ctx.HTML(http.StatusOK, tplCustomerForm)
}

func loadCustomerFormChoices(ctx *context.Context) bool {
	options, err := odm_service.CustomerDictionaryOptions(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	ctx.Data["CustomerDictionaryOptions"] = options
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
	// The edit form shows the owner read-only; the owner change dialog changes it.
	if selectedOwnerID > 0 {
		if owner, err := user_model.GetUserByID(ctx, selectedOwnerID); err == nil {
			ctx.Data["CustomerOwnerName"] = owner.GetDisplayName()
		} else {
			ctx.Data["CustomerOwnerName"] = "#" + strconv.FormatInt(selectedOwnerID, 10)
		}
	}
	return true
}
