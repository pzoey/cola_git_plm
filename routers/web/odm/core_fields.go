// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func readRequirementFields(ctx *context.Context) odm_service.RequirementInput {
	return odm_service.RequirementInput{
		CustomerID: ctx.FormInt64("customer_id"), ProjectID: ctx.FormInt64("project_id"),
		ProductVersionID: ctx.FormInt64("product_version_id"), Title: ctx.FormTrim("title"),
		Description: ctx.FormTrim("description"), DescriptionFormat: ctx.FormTrim("description_format"), ExpectedResult: ctx.FormTrim("expected_result"),
		AcceptanceCriteria: ctx.FormTrim("acceptance_criteria"), RequirementType: ctx.FormTrim("requirement_type"),
		SourceType: ctx.FormTrim("source_type"), CreatedBy: ctx.Doer.ID,
		BrandID: ctx.FormInt64("brand_id"), BrandPositionNote: ctx.FormTrim("brand_position_note"),
		ProductCategory: ctx.FormTrim("product_category"), ProductForm: ctx.FormTrim("product_form"),
		CapacitySpec: ctx.FormTrim("capacity_spec"), Texture: ctx.FormTrim("texture"),
		Color: ctx.FormTrim("color"), Efficacy: ctx.FormTrim("efficacy"),
		IngredientPreference: ctx.FormTrim("ingredient_preference"), Packaging: ctx.FormTrim("packaging"),
		TargetMarket: ctx.FormTrim("target_market"), TargetConsumer: ctx.FormTrim("target_consumer"),
		SalesChannel: ctx.FormTrim("sales_channel"), CompetitorBenchmark: ctx.FormTrim("competitor_benchmark"),
		UsageScenario: ctx.FormTrim("usage_scenario"), LaunchMilestone: ctx.FormTrim("launch_milestone"),
		MarketingSupport: ctx.FormTrim("marketing_support"), WhyChangeSupplier: ctx.FormTrim("why_change_supplier"),
		DecisionFocus: ctx.FormTrim("decision_focus"), BusinessChallenge: ctx.FormTrim("business_challenge"),
		WhyChooseUs: ctx.FormTrim("why_choose_us"), DecisionProcess: ctx.FormTrim("decision_process"),
		SubmitToken: ctx.FormString("submit_token"),
	}
}

func renderRequirementFields(ctx *context.Context, item *odm_model.ProjectRequirement, input odm_service.RequirementInput, ownerName string) {
	customers, _, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{Status: "enabled", Page: 1, PageSize: 1000})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if item != nil {
		found := false
		for _, c := range customers {
			found = found || c.ID == item.CustomerID
		}
		if !found {
			if c, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, item.CustomerID); err == nil {
				customers = append(customers, c)
			}
		}
	}
	projects, _, err := odm_service.ListVisibleProjects(ctx, ctx.Doer, "", "", "", 1, 1000)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	// Match the same membership boundary used by requirement writes.
	visibleProjects := make([]*odm_model.Project, 0)
	for _, project := range projects {
		allowed, err := odm_service.CanReadProject(ctx, ctx.Doer, project.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		if allowed {
			visibleProjects = append(visibleProjects, project)
		}
	}
	versions := make([]*odm_model.ProductVersion, 0)
	if input.ProjectID == 0 {
		products, _, err := odm_service.ListProducts(ctx, ctx.Doer, "", 1, 1000, "alphabetically")
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		for _, product := range products {
			items, err := odm_service.ListReadableProductVersions(ctx, ctx.Doer, product.ID)
			if err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			for _, version := range items {
				allowed, err := odm_service.CanReadProductVersionData(ctx, ctx.Doer, version.ID)
				if err != nil {
					ctx.ServerErrorAuto(err)
					return
				}
				if allowed {
					version.ProductName = product.ProductName
					versions = append(versions, version)
				}
			}
		}
	}
	hasCurrentVersion := input.ProductVersionID == 0
	for _, version := range versions {
		hasCurrentVersion = hasCurrentVersion || version.ID == input.ProductVersionID
	}
	types, err := odm_model.ListRequirementTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	activeTypeCount, hasCurrentType := 0, input.RequirementType == ""
	for _, typ := range types {
		if typ.Status == "enabled" {
			activeTypeCount++
		}
		if typ.Name == input.RequirementType {
			hasCurrentType = true
		}
	}
	if item != nil && input.RequirementType != "" && !hasCurrentType {
		types = append(types, &odm_model.RequirementType{Name: input.RequirementType, Status: "legacy"})
	}
	if !addRequirementContentFields(ctx, item, input) {
		return
	}
	ctx.Data["RequirementTypes"] = types
	ctx.Data["NoActiveRequirementTypes"] = activeTypeCount == 0
	ctx.Data["HasRequirementVersionOption"] = hasCurrentVersion
	ctx.Data["Title"] = "登记客户需求"
	if item != nil {
		ctx.Data["Title"] = "编辑客户需求"
	}
	ctx.Data["PageIsODMRequirements"] = true
	ctx.Data["Requirement"], ctx.Data["IsEdit"] = item, item != nil
	ctx.Data["Form"], ctx.Data["FormOwnerName"] = input, ownerName
	ctx.Data["Customers"], ctx.Data["Projects"], ctx.Data["ProductVersions"] = customers, visibleProjects, versions
	ctx.Data["ProductCategories"] = odm_model.ProductCategories
	if brands, err := odm_service.ListBrandOptions(ctx); err == nil {
		ctx.Data["Brands"] = brands
	}
	if item == nil {
		ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	}
	ctx.HTML(http.StatusOK, tplRequirementNew)
}

func loadRequirementForEdit(ctx *context.Context) *odm_model.ProjectRequirement {
	item, err := odm_model.GetProjectRequirementByID(ctx, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return nil
	}
	if err := odm_service.EnsureCanReadRequirement(ctx, ctx.Doer, item); err != nil {
		ctx.NotFound()
		return nil
	}
	return item
}

func RequirementEdit(ctx *context.Context) {
	item := loadRequirementForEdit(ctx)
	if item == nil {
		return
	}
	ownerName := ""
	if owner, err := user_model.GetUserByID(ctx, item.OwnerID); err == nil {
		ownerName = owner.Name
	}
	ctx.Data["OwnerUnavailable"] = ownerName == ""
	renderRequirementFields(ctx, item, odm_service.RequirementInput{
		CustomerID: item.CustomerID, ProjectID: item.ProjectID, ProductVersionID: item.ProductVersionID,
		Title: item.Title, Description: item.Description, DescriptionFormat: item.DescriptionFormat, ExpectedResult: item.ExpectedResult,
		AcceptanceCriteria: item.AcceptanceCriteria, RequirementType: item.RequirementType, OwnerID: item.OwnerID,
		SourceType: item.SourceType, SourceMailMessageID: item.SourceMailMessageID, SourceNote: item.SourceNote,
		BrandID: item.BrandID, BrandPositionNote: item.BrandPositionNote,
		ProductCategory: item.ProductCategory, ProductForm: item.ProductForm, CapacitySpec: item.CapacitySpec,
		Texture: item.Texture, Color: item.Color, Efficacy: item.Efficacy,
		IngredientPreference: item.IngredientPreference, Packaging: item.Packaging,
		TargetMarket: item.TargetMarket, TargetConsumer: item.TargetConsumer, SalesChannel: item.SalesChannel,
		CompetitorBenchmark: item.CompetitorBenchmark, UsageScenario: item.UsageScenario,
		LaunchMilestone: item.LaunchMilestone, MarketingSupport: item.MarketingSupport,
		WhyChangeSupplier: item.WhyChangeSupplier, DecisionFocus: item.DecisionFocus,
		BusinessChallenge: item.BusinessChallenge, WhyChooseUs: item.WhyChooseUs, DecisionProcess: item.DecisionProcess,
	}, ownerName)
}

func RequirementUpdate(ctx *context.Context) {
	files, removeIDs, ok := readRequirementUploads(ctx)
	if !ok {
		return
	}
	item := loadRequirementForEdit(ctx)
	if item == nil {
		return
	}
	input := readRequirementFields(ctx)
	input.CustomerID, input.ProjectID = item.CustomerID, item.ProjectID
	ownerName := ctx.FormTrim("owner_name")
	ownerID, err := odm_service.ResolveBusinessOwner(ctx, ownerName, item.OwnerID, item.OwnerID)
	if err == nil {
		input.OwnerID = ownerID
		_, err = odm_service.SaveRequirementContent(ctx, ctx.Doer, item.ID, input, files, removeIDs)
	}
	if err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		renderRequirementFields(ctx, item, input, ownerName)
		return
	}
	ctx.Flash.Success("客户需求已更新")
	ctx.Redirect(fmt.Sprintf("%s/odm/requirements/%d", setting.AppSubURL, item.ID))
}

func readProjectFields(ctx *context.Context) odm_service.CreateProjectInput {
	return odm_service.CreateProjectInput{
		ProjectCode: ctx.FormTrim("project_code"), ProjectName: ctx.FormTrim("project_name"),
		CustomerID: ctx.FormInt64("customer_id"), CustomerName: ctx.FormTrim("customer_name"),
		OwnerName: ctx.FormTrim("owner_name"), ProjectTypeID: ctx.FormInt64("project_type_id"),
		ProjectStatus: ctx.FormTrim("project_status"), Description: ctx.FormTrim("description"),
		TargetQuantity: ctx.FormInt64("target_quantity"), TargetAmount: ctx.FormTrim("target_amount"),
		PlanStartDate: ctx.FormTrim("plan_start_at"), PlanEndDate: ctx.FormTrim("plan_end_at"),
		BrandID: ctx.FormInt64("brand_id"), CreatedBy: ctx.Doer.ID,
		OpportunityType:       ctx.FormTrim("opportunity_type"),
		KickoffDate:           ctx.FormTrim("kickoff_at"),
		CustomerPainPoints:    ctx.FormTrim("customer_pain_points"),
		AnnualPurchaseAmount:  ctx.FormTrim("annual_purchase_amount"),
		ExpectedGrossMargin:   ctx.FormTrim("expected_gross_margin"),
		TargetLaunchDate:      ctx.FormTrim("target_launch_at"),
		CooperationBackground: ctx.FormTrim("cooperation_background"),
		CloseReason:           ctx.FormTrim("close_reason"),
		ProductCategories:     formStringValues(ctx, "product_categories"),
		SubmitToken:           ctx.FormString("submit_token"),
	}
}

func renderProjectFields(ctx *context.Context, item *odm_model.Project, input odm_service.CreateProjectInput) {
	customers, _, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{Status: "enabled", Page: 1, PageSize: 1000})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	types, err := odm_model.ListProjectTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	var brands []*odm_model.Brand
	if item != nil && item.CustomerID > 0 {
		brands, err = odm_service.ListProjectBrandOptions(ctx, item)
	} else {
		brands, err = odm_service.ListBrandOptions(ctx)
	}
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	brandCustomers, err := odm_service.BrandCustomerOptions(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if item != nil {
		ctx.Data["ProjectOwnerName"] = fmt.Sprintf("用户 #%d", item.OwnerID)
		if owner, err := user_model.GetUserByID(ctx, item.OwnerID); err == nil {
			ctx.Data["ProjectOwnerName"] = owner.Name
		}
	}
	ctx.Data["Title"] = "新增机会点"
	ctx.Data["PageIsODMProjects"] = true
	if item != nil {
		ctx.Data["Title"] = "编辑机会点"
	}
	ctx.Data["Project"], ctx.Data["IsEdit"] = item, item != nil
	ctx.Data["Form"], ctx.Data["Customers"], ctx.Data["ProjectTypes"] = input, customers, types
	ctx.Data["Brands"], ctx.Data["CanCreateBrand"] = brands, odm_service.CanCreateBrand(ctx.Doer)
	ctx.Data["BrandCustomerIDs"] = brandCustomers
	ctx.Data["ProductCategories"] = odm_model.ProductCategories
	selected := map[string]bool{}
	for _, category := range input.ProductCategories {
		if category != "" {
			selected[category] = true
		}
	}
	if item != nil {
		if leads, _, err := odm_model.ListLeads(ctx, odm_model.LeadListOptions{ProjectID: item.ID, Page: 1, PageSize: 1000}); err == nil {
			for _, lead := range leads {
				if lead.ProductCategory != "" {
					selected[lead.ProductCategory] = true
				}
			}
		}
	}
	ctx.Data["SelectedCategories"] = selected
	if item == nil {
		// A fresh token per rendered form keeps a double submit on the same
		// approval instance instead of creating a second one.
		ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
	}
	ctx.HTML(http.StatusOK, tplProjectNew)
}

func ProjectEdit(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, id) {
		return
	}
	item, err := odm_model.GetProjectByID(ctx, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	start, end := "", ""
	if !item.PlanStartAt.IsZero() {
		start = item.PlanStartAt.Format("2006-01-02")
	}
	if !item.PlanEndAt.IsZero() {
		end = item.PlanEndAt.Format("2006-01-02")
	}
	ownerName := ""
	if owner, err := user_model.GetUserByID(ctx, item.OwnerID); err == nil {
		ownerName = owner.Name
	}
	kickoff, launch := "", ""
	if !item.KickoffAt.IsZero() {
		kickoff = item.KickoffAt.Format("2006-01-02")
	}
	if !item.TargetLaunchAt.IsZero() {
		launch = item.TargetLaunchAt.Format("2006-01-02")
	}
	renderProjectFields(ctx, item, odm_service.CreateProjectInput{
		OwnerName:   ownerName,
		ProjectCode: item.ProjectCode, ProjectName: item.ProjectName, ProjectTypeID: item.ProjectTypeID,
		ProjectStatus: item.ProjectStatus, Description: item.Description, TargetQuantity: item.TargetQuantity,
		TargetAmount: strings.ReplaceAll(odm_service.FormatFen(item.TargetAmountFen), ",", ""), PlanStartDate: start, PlanEndDate: end,
		BrandID:         item.BrandID,
		OpportunityType: item.OpportunityType, KickoffDate: kickoff,
		CustomerPainPoints:   item.CustomerPainPoints,
		AnnualPurchaseAmount: strings.ReplaceAll(odm_service.FormatFen(item.AnnualPurchaseAmountFen), ",", ""),
		ExpectedGrossMargin:  odm_service.FormatBasisPoints(item.ExpectedGrossMarginBp),
		TargetLaunchDate:     launch, CooperationBackground: item.CooperationBackground, CloseReason: item.CloseReason,
	})
}

func ProjectUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, id) {
		return
	}
	item, err := odm_model.GetProjectByID(ctx, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	input := readProjectFields(ctx)
	if err := odm_service.UpdateProjectMainInfo(ctx, ctx.Doer, id, input); err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		renderProjectFields(ctx, item, input)
		return
	}
	if item, err = odm_model.GetProjectByID(ctx, id); err == nil {
		if syncErr := odm_service.SyncOpportunityCategoryLeads(ctx, ctx.Doer, item, input.ProductCategories); syncErr != nil {
			ctx.Flash.Warning("机会点资料已更新，但部分品类线索未创建：" + syncErr.Error())
			projectRedirect(ctx, id, "")
			return
		}
	}
	ctx.Flash.Success("机会点资料已更新")
	projectRedirect(ctx, id, "")
}

func ProjectTypes(ctx *context.Context) {
	types, err := odm_model.ListProjectTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"], ctx.Data["PageIsAdminODMProjectTypes"] = "机会点类型", true
	ctx.Data["ProjectTypes"] = types
	ctx.HTML(http.StatusOK, templates.TplName("admin/odm/project_types"))
}

func ProjectTypeSave(ctx *context.Context) {
	id, err := strconv.ParseInt(ctx.FormString("id"), 10, 64)
	if err != nil || id < 0 {
		ctx.Flash.Error("机会点类型 ID 无效")
	} else if err := odm_service.SaveProjectType(ctx, id, ctx.FormTrim("name"), ctx.FormTrim("status"), ctx.FormInt("sort_order")); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("机会点类型已保存")
	}
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/project-types")
}

func formStringValues(ctx *context.Context, name string) []string {
	if ctx.Req == nil {
		return nil
	}
	if ctx.Req.Form == nil {
		_ = ctx.Req.ParseForm()
	}
	return ctx.Req.Form[name]
}
