// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplLeadList   templates.TplName = "odm/lead_list"
	tplLeadNew    templates.TplName = "odm/lead_new"
	tplLeadDetail templates.TplName = "odm/lead_detail"
)

func leadPath(id int64) string {
	return setting.AppSubURL + "/odm/leads/" + strconv.FormatInt(id, 10)
}

func LeadList(ctx *context.Context) {
	page := listPageNum(ctx, "page")
	pageSize := resolveListPageSize(ctx, "lead")
	keyword := ctx.FormTrim("q")
	grid := leadGrid(ctx)
	items, total, err := odm_service.ListLeadsForUser(ctx, ctx.Doer, odm_model.LeadListOptions{Keyword: keyword, Page: page, PageSize: pageSize, ListSpec: grid.Spec()})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "线索"
	ctx.Data["PageIsODMLeads"] = true
	ctx.Data["Leads"] = odm_service.DecorateLeads(ctx, ctx.Doer, items)
	ctx.Data["Keyword"] = keyword
	ctx.Data["Total"] = total
	publishListPager(ctx, "lead", total, page, pageSize)
	batch := publishListTools(ctx, "lead", "/odm/leads", leadBatchActions()...)
	publishListToolbar(ctx, leadToolbar, grid, batch)
	rememberListQuery(ctx, "/odm/leads", listReturnCookieLeads)
	ctx.HTML(http.StatusOK, tplLeadList)
}

func readLeadFields(ctx *context.Context) odm_service.LeadInput {
	return odm_service.LeadInput{
		Name:                ctx.FormTrim("name"),
		CustomerID:          ctx.FormInt64("customer_id"),
		ProjectID:           ctx.FormInt64("project_id"),
		ProductID:           ctx.FormInt64("product_id"),
		SalesExpectation:    ctx.FormTrim("sales_expectation"),
		TargetQuantity:      ctx.FormInt("target_quantity"),
		ProductCategory:     ctx.FormTrim("product_category"),
		FirstOrderQuantity:  ctx.FormInt("first_order_quantity"),
		AnnualQuantity:      ctx.FormInt("annual_quantity"),
		TargetRetailPrice:   ctx.FormTrim("target_retail_price"),
		FactoryPrice:        ctx.FormTrim("factory_price"),
		PaymentTerms:        ctx.FormTrim("payment_terms"),
		DeliveryRequirement: ctx.FormTrim("delivery_requirement"),
		MOQRequirement:      ctx.FormTrim("moq_requirement"),
		CooperationMode:     ctx.FormTrim("cooperation_mode"),
		BusinessStage:       ctx.FormTrim("business_stage"),
		Status:              ctx.FormTrim("status"),
		ConversionRate:      ctx.FormInt("conversion_rate"),
		ExpectedAmount:      ctx.FormTrim("expected_amount"),
		ExpectedCloseAt:     ctx.FormTrim("expected_close_at"),
		CreatedBy:           ctx.Doer.ID,
		SubmitToken:         ctx.FormString("submit_token"),
		LeadBriefInput:      readLeadBriefFields(ctx),
	}
}

// readLeadBriefFields reads the product brief fields that moved from the
// requirement to the lead in v419.
func readLeadBriefFields(ctx *context.Context) odm_service.LeadBriefInput {
	return odm_service.LeadBriefInput{
		BrandID: ctx.FormInt64("brand_id"), BrandPositionNote: ctx.FormTrim("brand_position_note"),
		ProductForm: ctx.FormTrim("product_form"), CapacitySpec: ctx.FormTrim("capacity_spec"),
		Texture: ctx.FormTrim("texture"), Color: ctx.FormTrim("color"), Efficacy: ctx.FormTrim("efficacy"),
		IngredientPreference: ctx.FormTrim("ingredient_preference"), Packaging: ctx.FormTrim("packaging"),
		TargetMarket: ctx.FormTrim("target_market"), TargetConsumer: ctx.FormTrim("target_consumer"),
		SalesChannel: ctx.FormTrim("sales_channel"), CompetitorBenchmark: ctx.FormTrim("competitor_benchmark"),
		UsageScenario: ctx.FormTrim("usage_scenario"), LaunchMilestone: ctx.FormTrim("launch_milestone"),
		MarketingSupport: ctx.FormTrim("marketing_support"), WhyChangeSupplier: ctx.FormTrim("why_change_supplier"),
		DecisionFocus: ctx.FormTrim("decision_focus"), BusinessChallenge: ctx.FormTrim("business_challenge"),
		WhyChooseUs: ctx.FormTrim("why_choose_us"), DecisionProcess: ctx.FormTrim("decision_process"),
	}
}

func renderLeadFields(ctx *context.Context, item *odm_model.Lead, input odm_service.LeadInput, ownerName string) {
	customers, _, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{Status: "enabled", Page: 1, PageSize: 1000})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if item != nil {
		found := false
		for _, customer := range customers {
			found = found || customer.ID == item.CustomerID
		}
		if !found {
			if customer, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, item.CustomerID); err == nil {
				customers = append(customers, customer)
			}
		}
	}
	projects, _, err := odm_service.ListVisibleProjects(ctx, ctx.Doer, "", "", "", 1, 1000)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	products, _, err := odm_service.ListProducts(ctx, ctx.Doer, "", 1, 1000, "alphabetically")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Products"] = products
	if item != nil {
		view := odm_service.DecorateLeads(ctx, ctx.Doer, []*odm_model.Lead{item})[0]
		ctx.Data["LeadProductName"] = view.ProductName
	}
	ctx.Data["Title"] = "新建线索"
	if item != nil {
		ctx.Data["Title"] = "编辑线索"
		ctx.Data["IsEdit"] = true
		ctx.Data["Lead"] = item
	}
	if ctx.FormInt64("project_id") > 0 && input.ProjectID == ctx.FormInt64("project_id") {
		ctx.Data["ProjectLocked"] = ctx.FormString("lock_project") == "1" || ctx.Data["ProjectLocked"] == true
	}
	ctx.Data["PageIsODMLeads"] = true
	ctx.Data["Customers"] = customers
	ctx.Data["Projects"] = projects
	ctx.Data["Form"] = input
	ctx.Data["FormOwnerName"] = ownerName
	ctx.Data["FormExpectedAmount"] = input.ExpectedAmount
	ctx.Data["FormExpectedCloseAt"] = input.ExpectedCloseAt
	ctx.Data["FormTargetRetailPrice"] = input.TargetRetailPrice
	ctx.Data["FormFactoryPrice"] = input.FactoryPrice
	ctx.Data["ProductCategories"] = odm_model.ProductCategories
	ctx.Data["CooperationModes"] = odm_model.CooperationModes
	currentStage := ""
	if item != nil {
		currentStage = item.BusinessStage
	}
	stageOptions, err := leadStageOptions(ctx, currentStage)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["LeadStageOptions"] = stageOptions
	brandNames := map[int64]string{}
	if brands, err := odm_service.ListBrandOptions(ctx); err == nil {
		ctx.Data["Brands"] = brands
		for _, brand := range brands {
			if brand != nil {
				brandNames[brand.ID] = brand.BrandName
			}
		}
	}
	ctx.Data["BrandNames"] = brandNames
	if item == nil {
		ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	}
	ctx.HTML(http.StatusOK, tplLeadNew)
}

func LeadNew(ctx *context.Context) {
	input := odm_service.LeadInput{OwnerID: ctx.Doer.ID}
	// Customer, brand and legacy requirement/product query parameters are
	// ignored; the create form starts from the opportunity when one is given.
	if projectID := ctx.FormInt64("project_id"); projectID > 0 {
		if !requireProjectMembership(ctx, projectID) {
			return
		}
		project, err := odm_model.GetProjectByID(ctx, projectID)
		if err != nil {
			ctx.NotFound()
			return
		}
		input.ProjectID = project.ID
		input.CustomerID = project.CustomerID
		input.BrandID = project.BrandID
		ctx.Data["ProjectLocked"] = true
	}
	renderLeadFields(ctx, nil, input, ctx.Doer.Name)
}

func LeadCreate(ctx *context.Context) {
	input := readLeadFields(ctx)
	if input.ProjectID > 0 && !requireProjectMembership(ctx, input.ProjectID) {
		return
	}
	ownerName := ctx.FormTrim("owner_name")
	ownerID, err := odm_service.ResolveBusinessOwner(ctx, ownerName, ctx.Doer.ID, 0)
	var item *odm_model.Lead
	if err == nil {
		input.OwnerID = ownerID
		item, err = odm_service.CreateLead(ctx, ctx.Doer, input)
	}
	if err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		if ctx.FormString("lock_project") == "1" {
			ctx.Data["ProjectLocked"] = true
		}
		renderLeadFields(ctx, nil, input, ownerName)
		return
	}
	reportApprovalStatus(ctx, "线索已创建", item.IsApproved)
	ctx.Redirect(leadPath(item.ID))
}

// Lead detail tabs (PRD/SDD §24.7).
const (
	leadTabProduct      = "product"
	leadTabRequirements = "requirements"
	leadTabTasks        = "tasks"
	leadTabProfile      = "profile"
	leadTabFollowups    = "followups"
	leadTabAttachments  = "attachments"
	leadTabOrders       = "orders"
)

func normalizeLeadTab(tab string) string {
	switch tab {
	case leadTabProduct, leadTabRequirements, leadTabTasks, leadTabProfile, leadTabFollowups, leadTabAttachments, leadTabOrders:
		return tab
	default:
		return leadTabProfile
	}
}

// LeadDetail shows one lead: the「方案清单」of its product repository, its
// requirements and their action items, each in its own tab with server-side
// pagination; the right column holds the summary and common actions.
func LeadDetail(ctx *context.Context) {
	renderLeadDetail(ctx, http.StatusOK, normalizeLeadTab(ctx.FormTrim("tab")))
}

func renderLeadDetail(ctx *context.Context, status int, tab string) {
	id := ctx.PathParamInt64("id")
	view, err := odm_service.GetLeadView(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	assignListReturnURL(ctx, "/odm/leads", listReturnCookieLeads)
	ctx.Data["LeadBusinessStageLabel"] = leadStageLabel(ctx, view.Lead.BusinessStage)
	page := listPageNum(ctx, "page")
	pageSize := resolveListPageSize(ctx, "lead_detail")

	plan, err := odm_service.GetLeadProductPlan(ctx, ctx.Doer, view.Lead, page, pageSize)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	requirementTotal, err := odm_service.CountLeadRequirements(ctx, ctx.Doer, id)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	taskTotal, err := odm_service.CountLeadTasks(ctx, ctx.Doer, id)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	_, followupTotal, err := odm_model.ListLeadFollowups(ctx, id, 1, 1)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	orderTotal, err := odm_model.CountProjectOrdersByLeadID(ctx, id)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	activeTotal := plan.Total
	var ordersPager *ListPager
	switch tab {
	case leadTabRequirements:
		requirements, total, err := odm_service.ListLeadRequirements(ctx, ctx.Doer, view.Lead, page, pageSize)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		linkable, err := odm_service.ListLinkableRequirementsForLead(ctx, ctx.Doer, view.Lead)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["LeadRequirements"] = requirements
		ctx.Data["LinkableRequirements"] = linkable
		activeTotal = total
	case leadTabTasks:
		tasks, total, err := odm_service.ListLeadTasks(ctx, ctx.Doer, view.Lead, page, pageSize)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["LeadTasks"] = tasks
		activeTotal = total
	case leadTabProfile:
		activeTotal = 0
	case leadTabFollowups:
		canAdd, err := odm_service.CanAddLeadFollowup(ctx, ctx.Doer, view.Lead)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["CanAddLeadFollowup"] = canAdd
		followups, total, err := odm_model.ListLeadFollowups(ctx, id, page, pageSize)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		for _, followup := range followups {
			if user, userErr := user_model.GetUserByID(ctx, followup.CreatedBy); userErr == nil {
				followup.CreatedByName = user.Name
				if user.FullName != "" {
					followup.CreatedByName = user.FullName
				}
			}
		}
		kinds, err := odm_model.LeadMailFollowupKinds(ctx, id, followups)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["Followups"] = followups
		ctx.Data["LeadMailSourceKinds"] = kinds
		activeTotal = total
	case leadTabAttachments:
		files, total, err := odm_model.ListLeadAttachments(ctx, id, page, pageSize)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		type leadFileView struct {
			*odm_model.LeadAttachment
			UploaderName string
		}
		items := make([]leadFileView, 0, len(files))
		for _, file := range files {
			items = append(items, leadFileView{LeadAttachment: file, UploaderName: "来自邮件"})
		}
		ctx.Data["LeadAttachments"] = items
		activeTotal = total
	case leadTabOrders:
		if err := prepareLeadOrderEntry(ctx, view.Lead); err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		orders, total, err := odm_service.ListLeadOrderItems(ctx, id)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["LeadOrders"], ordersPager = paginateList(ctx, "lead_detail", "page", orders)
		activeTotal = total
	}

	ctx.Data["Title"] = view.Name
	ctx.Data["PageIsODMLeads"] = true
	ctx.Data["Lead"] = view
	ctx.Data["ActiveTab"] = tab
	ctx.Data["ProductPlan"] = plan
	ctx.Data["LeadProductMatchable"] = view.Lead.IsApproved && odm_model.IsLeadEffectiveStatus(view.Lead.Status) && view.Lead.ProductID == 0
	ctx.Data["RequirementTotal"] = requirementTotal
	ctx.Data["TaskTotal"] = taskTotal
	ctx.Data["FollowupTotal"] = followupTotal
	ctx.Data["OrderTotal"] = orderTotal
	ctx.Data["Link"] = leadPath(id)
	if ordersPager != nil {
		ctx.Data["ListPager"] = ordersPager
	} else {
		publishListPager(ctx, "lead_detail", activeTotal, page, pageSize)
	}
	agendaTasks, _, err := odm_service.ListLeadTasks(ctx, ctx.Doer, view.Lead, 1, 20)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	assignDetailAgenda(ctx, odm_service.TodoItemsFromTasks(agendaTasks, time.Now()),
		append(odm_service.CalendarEventsFromTasks(agendaTasks), odm_service.CalendarEventsFromLeads([]*odm_model.Lead{view.Lead})...),
		leadPath(id)+"?tab="+tab+"&")
	ctx.HTML(status, tplLeadDetail)
}

func LeadEdit(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	view, err := odm_service.GetLeadView(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	input := odm_service.LeadInput{
		Name:                view.Name,
		CustomerID:          view.CustomerID,
		ProjectID:           view.ProjectID,
		ProductID:           view.Lead.ProductID,
		SalesExpectation:    view.SalesExpectation,
		TargetQuantity:      view.TargetQuantity,
		ProductCategory:     view.ProductCategory,
		FirstOrderQuantity:  view.FirstOrderQuantity,
		AnnualQuantity:      view.AnnualQuantity,
		TargetRetailPrice:   strings.ReplaceAll(view.TargetRetailPriceText, ",", ""),
		FactoryPrice:        strings.ReplaceAll(view.FactoryPriceText, ",", ""),
		PaymentTerms:        view.PaymentTerms,
		DeliveryRequirement: view.DeliveryRequirement,
		MOQRequirement:      view.MOQRequirement,
		CooperationMode:     view.CooperationMode,
		BusinessStage:       view.Lead.BusinessStage,
		Status:              view.Status,
		ConversionRate:      view.ConversionRate,
		ExpectedAmount:      strings.ReplaceAll(view.ExpectedAmountText, ",", ""),
		OwnerID:             view.OwnerID,
		CreatedBy:           view.CreatedBy,
		LeadBriefInput:      odm_service.LeadBriefFromLead(view.Lead),
	}
	if view.ExpectedCloseAt != nil && !view.ExpectedCloseAt.IsZero() {
		input.ExpectedCloseAt = view.ExpectedCloseAt.Format("2006-01-02")
	}
	ownerName := view.OwnerName
	if owner, err := user_model.GetUserByID(ctx, view.OwnerID); err == nil {
		ownerName = owner.Name
	}
	renderLeadFields(ctx, view.Lead, input, ownerName)
}

func LeadUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	lead, err := odm_service.GetReadableLead(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	input := readLeadFields(ctx)
	// The owner is changed only through the owner change dialog
	// (odm:lead:owner-change); the edit form keeps it.
	ownerName := ""
	if owner, ownerErr := user_model.GetUserByID(ctx, lead.OwnerID); ownerErr == nil {
		ownerName = owner.Name
	}
	input.OwnerID = lead.OwnerID
	err = odm_service.UpdateLead(ctx, ctx.Doer, id, input)
	if err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		renderLeadFields(ctx, lead, input, ownerName)
		return
	}
	ctx.Flash.Success("线索已更新")
	ctx.Redirect(leadPath(id))
}

func LeadProductMatch(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	lead, err := odm_service.GetReadableLead(ctx, ctx.Doer, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	if _, err := odm_service.GetLeadForProductMatch(ctx, ctx.Doer, id); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(leadPath(id) + "?tab=product")
		return
	}
	keyword := ctx.FormTrim("q")
	if !ctx.Req.URL.Query().Has("q") {
		keyword = lead.Name
	}
	page, size := listPageNum(ctx, "page"), resolveListPageSize(ctx, "lead_detail")
	products, total, err := odm_service.ListLeadProductMatchCandidates(ctx, ctx.Doer, lead.ProjectID, keyword, page, size)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "匹配产品"
	ctx.Data["PageIsODMLeads"] = true
	ctx.Data["Lead"] = lead
	ctx.Data["Products"] = products
	ctx.Data["Keyword"] = keyword
	ctx.Data["MatchURL"] = leadPath(id) + "/match-product"
	publishListPager(ctx, "lead_detail", total, page, size)
	ctx.RespHeader().Add("Vary", "X-ODM-Product-Match")
	if ctx.Req.Header.Get("X-ODM-Product-Match") == "results" {
		ctx.RespHeader().Set("Cache-Control", "no-store")
		ctx.HTML(http.StatusOK, "odm/components/lead_product_match_results")
		return
	}
	ctx.HTML(http.StatusOK, "odm/lead_product_match")
}

func LeadProductMatchSave(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if _, err := odm_service.GetReadableLead(ctx, ctx.Doer, id); err != nil {
		ctx.NotFound()
		return
	}
	if err := odm_service.MatchLeadProduct(ctx, ctx.Doer, id, ctx.FormInt64("product_id")); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(leadPath(id) + "/match-product")
		return
	}
	ctx.Flash.Success("已绑定产品")
	ctx.Redirect(leadPath(id) + "?tab=product")
}

func LeadFollowupCreate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if _, err := odm_service.GetReadableLead(ctx, ctx.Doer, id); err != nil {
		ctx.NotFound()
		return
	}
	err := odm_service.AppendLeadFollowup(ctx, ctx.Doer, id, ctx.FormTrim("content"))
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("跟进记录已添加")
	}
	ctx.Redirect(leadPath(id) + "?tab=followups")
}

func LeadDelete(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if err := odm_service.DeleteLead(ctx, ctx.Doer, id); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(leadPath(id))
		return
	}
	ctx.Flash.Success("线索已删除")
	ctx.Redirect(setting.AppSubURL + "/odm/leads")
}

// LeadRequirementLink assigns a requirement without a lead (historical data)
// of the same customer to the lead; the service refuses owned requirements.
func LeadRequirementLink(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if err := odm_service.LinkRequirementToLead(ctx, ctx.Doer, ctx.FormInt64("requirement_id"), id); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("已关联工作事项")
	}
	ctx.Redirect(leadPath(id) + "?tab=requirements")
}

// LeadRequirementUnlink removes an extra link of a historical requirement
// with several leads; the service refuses to remove the only link.
func LeadRequirementUnlink(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if err := odm_service.UnlinkRequirementFromLead(ctx, ctx.Doer, ctx.PathParamInt64("requirement_id"), id); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("已解除与需求的关联")
	}
	ctx.Redirect(leadPath(id) + "?tab=requirements")
}
