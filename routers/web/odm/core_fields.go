// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
		AcceptanceCriteria: ctx.FormTrim("acceptance_criteria"), RequirementTypeID: ctx.FormInt64("requirement_type_id"),
		Priority: ctx.FormTrim("priority"), ExpectedCompletionDate: ctx.FormTrim("expected_completion_date"),
		SourceType: ctx.FormTrim("source_type"), CreatedBy: ctx.Doer.ID,
		SubmitToken: ctx.FormString("submit_token"),
		ExtForm:     requirementPostedForm(ctx),
		// T07: the confirmed action items of the category template; only
		// read on create.
		Process: odm_service.ReadRequirementProcessSelection(requirementPostedForm(ctx)),
		LeadID:  ctx.FormInt64("lead_id"),
		Nature:  ctx.FormTrim("nature"), SourceRequirementID: ctx.FormInt64("source_requirement_id"),
		// T09: the BOM lines to quote, chosen on the create page of a lead.
		BOMIDs: readInquiryBOMIDs(requirementPostedForm(ctx)),
	}
}

// readInquiryBOMIDs reads the checked「待询价 BOM 明细」rows; the service
// checks each line against the lead.
func readInquiryBOMIDs(form url.Values) []int64 {
	ids := make([]int64, 0)
	for _, raw := range form["inquiry_bom_ids"] {
		id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

// loadRequirementInquiryBOM fills the「待询价 BOM 明细」card of a new
// requirement registered from a lead: the formal BOM lines of the readable
// configuration versions of the lead's product. Opened from the
// 「发起物料询价」entry (inquiry=1), lines whose material is still
// 「未询价」are checked; after a failed save the posted choice is kept.
func loadRequirementInquiryBOM(ctx *context.Context, input odm_service.RequirementInput) bool {
	lead, err := odm_service.GetReadableLead(ctx, ctx.Doer, input.LeadID)
	if err != nil {
		ctx.NotFound()
		return false
	}
	checked := make(map[int64]bool, len(input.BOMIDs))
	for _, id := range input.BOMIDs {
		checked[id] = true
	}
	preselect := ctx.Req.Method == http.MethodGet && ctx.FormString("inquiry") == "1"
	options, err := odm_service.ListLeadInquiryBOM(ctx, ctx.Doer, lead, checked, preselect)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	ctx.Data["InquiryBOM"] = options
	return true
}

// requirementPostedForm returns the posted form values, including multipart
// values, so the service reads the category extension fields from it.
func requirementPostedForm(ctx *context.Context) url.Values {
	if ctx.Req == nil {
		return url.Values{}
	}
	if ctx.Req.Form == nil {
		_ = ctx.Req.ParseForm()
	}
	if ctx.Req.Form == nil {
		return url.Values{}
	}
	return ctx.Req.Form
}

// setRequirementSaveError shows the save error and, for extension field
// errors, the message next to each field.
func setRequirementSaveError(ctx *context.Context, err error) {
	ctx.Data["ErrorMsg"] = err.Error()
	var fieldErrs odm_service.FieldErrors
	if errors.As(err, &fieldErrs) {
		ctx.Data["RequirementExtFieldErrors"] = fieldErrs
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
	// T16: the customer and opportunity are shown read-only; they always
	// follow the requirement's lead (create) or the saved record (edit).
	var formCustomer *odm_model.Customer
	for _, customer := range customers {
		if customer.ID == input.CustomerID {
			formCustomer = customer
			break
		}
	}
	var formProject *odm_model.Project
	for _, project := range visibleProjects {
		if project.ID == input.ProjectID {
			formProject = project
			break
		}
	}
	ctx.Data["FormCustomer"], ctx.Data["FormProject"] = formCustomer, formProject
	var leadProductID int64
	if item != nil {
		leads, _, err := odm_service.ListLeadsForUser(ctx, ctx.Doer, odm_model.LeadListOptions{RequirementID: item.ID, Page: 1, PageSize: 50})
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["RequirementLeads"] = odm_service.DecorateLeads(ctx, ctx.Doer, leads)
		if len(leads) == 1 {
			leadProductID = leads[0].ProductID
		}
	} else if input.LeadID > 0 {
		lead, err := odm_service.GetReadableLead(ctx, ctx.Doer, input.LeadID)
		if err != nil {
			ctx.NotFound()
			return
		}
		leadProductID = lead.ProductID
	}
	versions := make([]*odm_model.ProductVersion, 0)
	if leadProductID > 0 {
		items, err := odm_service.ListReadableProductVersions(ctx, ctx.Doer, leadProductID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		for _, version := range items {
			if strings.TrimSpace(version.BranchName) == "" {
				continue
			}
			allowed, err := odm_service.CanUserReadProductVersion(ctx, ctx.Doer, version.ID)
			if err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			if allowed {
				versions = append(versions, version)
			}
		}
	} else if item != nil && input.ProjectID == 0 {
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
	activeTypes := make([]*odm_model.RequirementType, 0, len(types))
	for _, typ := range types {
		if typ.Status == "enabled" {
			activeTypes = append(activeTypes, typ)
		}
	}
	fieldErrs, _ := ctx.Data["RequirementExtFieldErrors"].(odm_service.FieldErrors)
	var posted url.Values
	if ctx.Req != nil && ctx.Req.Method == http.MethodPost {
		posted = input.ExtForm
	}
	if item != nil {
		// The category and its schema version are fixed on an existing record.
		section, err := odm_service.RequirementExtFormForEdit(ctx, item, posted, fieldErrs)
		if err != nil {
			ctx.Data["RequirementExtLoadError"] = err.Error()
		} else if section != nil {
			ctx.Data["RequirementExtSections"] = []*odm_service.RequirementExtFormSection{section}
		}
		if item.RequirementTypeID > 0 {
			if typ, err := odm_model.GetRequirementTypeByID(ctx, item.RequirementTypeID); err == nil {
				ctx.Data["RequirementCategory"] = typ
			}
		}
		heritage, err := odm_service.LoadRequirementHeritage(ctx, ctx.Doer, item)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["RequirementHeritage"] = heritage
	} else {
		// Basic requirement review (PRD §26.7): warn on the new form when the
		// requirement object has no enabled flow; the service refuses the save.
		reviewFlow, err := odm_model.GetEnabledApprovalDefinition(ctx, "requirement")
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		if reviewFlow == nil {
			ctx.Data["RequirementReviewMissing"] = odm_service.ErrRequirementReviewFlowMissing.Error()
		}
		if strings.TrimSpace(input.Nature) == "" {
			input.Nature = odm_model.RequirementNatureNew
		}
		ctx.Data["IsChangeRequirement"] = input.Nature == odm_model.RequirementNatureChange
		if input.LeadID > 0 {
			choices, err := odm_service.ListLeadRequirementChoices(ctx, ctx.Doer, input.LeadID)
			if err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			ctx.Data["SourceRequirementChoices"] = choices
		}
		// T01/T03: a known lead lists only the categories its business stage
		// may start; CreateRequirement checks again. No enabled stage, no filter.
		// T16: the stage and its categories are shown for new and change alike;
		// only a new requirement filters the category picker.
		var stageView *requirementLeadStageView
		var stageAllowed map[string]bool
		if input.LeadID > 0 {
			if lead, err := odm_service.GetReadableLead(ctx, ctx.Doer, input.LeadID); err == nil {
				allowed, filter, hint, err := odm_service.LeadRequirementTypeFilter(ctx, lead)
				if err != nil {
					ctx.ServerErrorAuto(err)
					return
				}
				stageView = &requirementLeadStageView{Label: leadStageLabel(ctx, lead.BusinessStage), Restricted: filter, Hint: hint}
				if filter {
					stageAllowed = allowed
					filtered := make([]*odm_model.RequirementType, 0, len(activeTypes))
					for _, typ := range activeTypes {
						if allowed[typ.Code] {
							filtered = append(filtered, typ)
							stageView.AllowedNames = append(stageView.AllowedNames, typ.Name)
						}
					}
					if stageView.Hint == "" && len(filtered) == 0 {
						stageView.Hint = "所属线索的业务阶段没有可发起的工作事项分类，请联系管理员在「线索业务阶段」中配置"
					}
					if input.Nature != odm_model.RequirementNatureChange {
						activeTypes = filtered
						ctx.Data["LeadStageCategoryHint"] = stageView.Hint
					}
				}
			}
		}
		if input.LeadID > 0 && input.ProjectID > 0 {
			readable, err := odm_service.CanReadProject(ctx, ctx.Doer, input.ProjectID)
			if err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			if readable {
				project, err := odm_model.GetProjectByID(ctx, input.ProjectID)
				if err != nil {
					ctx.ServerErrorAuto(err)
					return
				}
				people, err := odm_service.ListProjectTeamPeople(ctx, project, false)
				if err != nil {
					ctx.ServerErrorAuto(err)
					return
				}
				// The owner list is the opportunity team, as in the lead draft;
				// action item assignees are offered once the opportunity is effective.
				ctx.Data["OwnerTeamPeople"] = people
				if project.IsApproved {
					ctx.Data["ProcessTeamPeople"] = people
				}
			}
		}
		var postedProcess *odm_service.RequirementProcessSelection
		if posted != nil {
			postedProcess = input.Process
		}
		if input.Nature == odm_model.RequirementNatureChange {
			if !loadChangeRequirementForm(ctx, &input, posted, postedProcess, fieldErrs) {
				return
			}
			// T16: warn when the original's category is outside the lead's
			// stage; ensureLeadStageAllowsCategory still decides on save.
			if category, ok := ctx.Data["RequirementCategory"].(*odm_model.RequirementType); ok && category != nil && stageView != nil && stageView.Restricted && !stageAllowed[category.Code] {
				stageName := stageView.Label
				if stageName == "" {
					stageName = "未设置"
				}
				stageView.ChangeBlocked = fmt.Sprintf("原工作事项分类「%s」不在线索阶段「%s」可发起范围内，保存时会被拒绝", category.Name, stageName)
			}
		} else {
			sections, err := odm_service.RequirementExtFormsForNew(ctx, activeTypes, input.RequirementTypeID, posted, fieldErrs, requirementFillContext(ctx, input))
			if err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			ctx.Data["RequirementExtSections"] = sections
			processSections, err := odm_service.BuildRequirementProcessForm(ctx, activeTypes, postedProcess)
			if err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			ctx.Data["RequirementProcessSections"] = processSections
		}
		processSections, _ := ctx.Data["RequirementProcessSections"].([]*odm_service.ProcessFormSection)
		people, _ := ctx.Data["ProcessTeamPeople"].([]odm_service.ProjectTeamPerson)
		odm_service.FillProcessAssigneeDefaults(processSections, people, ctx.Doer.ID, input.OwnerID)
		ctx.Data["SelectedRequirementTypeID"] = input.RequirementTypeID
		if stageView != nil {
			ctx.Data["LeadStage"] = stageView
		}
		// T16: on a fresh page the lead (and for a change the original
		// requirement) is chosen before the rest of the form is shown. A
		// posted form is always shown so nothing typed is hidden.
		_, hasSource := ctx.Data["SelectedSourceRequirement"].(*odm_service.RequirementChoice)
		ctx.Data["RequirementBasisPending"] = ctx.Req != nil && ctx.Req.Method == http.MethodGet &&
			(input.LeadID <= 0 || (input.Nature == odm_model.RequirementNatureChange && !hasSource))
	}
	ctx.Data["RequirementPriorities"] = requirementPriorityOptions()
	if !addRequirementContentFields(ctx, item, input) {
		return
	}
	ctx.Data["RequirementTypes"] = activeTypes
	ctx.Data["NoActiveRequirementTypes"] = len(activeTypes) == 0
	ctx.Data["HasRequirementVersionOption"] = hasCurrentVersion
	ctx.Data["Title"] = "登记工作事项"
	if item != nil {
		ctx.Data["Title"] = "编辑需求"
	}
	ctx.Data["PageIsODMRequirements"] = true
	ctx.Data["Requirement"], ctx.Data["IsEdit"] = item, item != nil
	ctx.Data["Form"], ctx.Data["FormOwnerName"] = input, ownerName
	ctx.Data["Customers"], ctx.Data["Projects"], ctx.Data["ProductVersions"] = customers, visibleProjects, versions
	if item == nil {
		ctx.Data["ApprovalSubmitToken"] = odm_service.NewApprovalTraceID()
		if ctx.Data["LeadLocked"] != true && !loadRequirementLeadOptions(ctx, input, customers, visibleProjects) {
			return
		}
		if input.LeadID > 0 && !loadRequirementInquiryBOM(ctx, input) {
			return
		}
	}
	ctx.HTML(http.StatusOK, tplRequirementNew)
}

// loadChangeRequirementForm fills the historical schema and action item card
// of a new change requirement from the selected original requirement.
func loadChangeRequirementForm(ctx *context.Context, input *odm_service.RequirementInput, posted url.Values, postedProcess *odm_service.RequirementProcessSelection, fieldErrs odm_service.FieldErrors) bool {
	if input == nil || input.SourceRequirementID <= 0 {
		return true
	}
	source, err := odm_model.GetProjectRequirementByID(ctx, input.SourceRequirementID)
	if err != nil {
		if strings.Contains(err.Error(), "工作事项不存在") || strings.Contains(err.Error(), "工作事项ID无效") {
			ctx.Data["ChangeSourceError"] = "原工作事项不存在"
			return true
		}
		ctx.ServerErrorAuto(err)
		return false
	}
	if err := odm_service.EnsureCanReadRequirement(ctx, ctx.Doer, source); err != nil {
		ctx.Data["ChangeSourceError"] = "无权读取所选原工作事项"
		return true
	}
	leadIDs, err := odm_model.ListLeadIDsByRequirement(ctx, source.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	sameLead := false
	for _, leadID := range leadIDs {
		if leadID == input.LeadID {
			sameLead = true
			break
		}
	}
	if !sameLead {
		ctx.Data["ChangeSourceError"] = "原工作事项与本次需求必须属于同一条线索"
		return true
	}
	if input.RequirementTypeID > 0 && input.RequirementTypeID != source.RequirementTypeID {
		ctx.Data["ChangeSourceError"] = "变更工作事项的分类必须与原工作事项一致"
		return true
	}
	input.RequirementTypeID = source.RequirementTypeID
	input.RequirementType = source.RequirementType
	if typ, err := odm_model.GetRequirementTypeByID(ctx, source.RequirementTypeID); err == nil {
		ctx.Data["RequirementCategory"] = typ
	}
	ctx.Data["SelectedSourceRequirement"] = &odm_service.RequirementChoice{
		ID: source.ID, RequirementCode: source.RequirementCode, Title: source.Title,
	}
	// T16: the original's nature, saved versions and skipped items are shown
	// on the form; an unreadable record only hides the summary.
	if heritage, err := odm_service.LoadRequirementHeritage(ctx, ctx.Doer, source); err == nil {
		ctx.Data["SourceRequirementHeritage"] = heritage
	}
	section, err := odm_service.RequirementExtFormForChange(ctx, source, posted, fieldErrs, requirementFillContext(ctx, *input))
	if err != nil {
		ctx.Data["RequirementExtLoadError"] = err.Error()
	} else if section != nil {
		if section.LoadError != "" {
			ctx.Data["RequirementExtLoadError"] = section.LoadError
		}
		ctx.Data["RequirementExtSections"] = []*odm_service.RequirementExtFormSection{section}
	}
	processSection, err := odm_service.BuildChangeRequirementProcessForm(ctx, source, postedProcess)
	if err != nil {
		ctx.Data["ChangeProcessLoadError"] = err.Error()
		return true
	}
	ctx.Data["RequirementProcessSections"] = []*odm_service.ProcessFormSection{processSection}
	return true
}

// requirementLeadStageView is the business stage of the create-time lead
// and the categories it may start (T01/T03), shown on the registration page.
type requirementLeadStageView struct {
	Label         string
	Restricted    bool
	AllowedNames  []string
	Hint          string
	ChangeBlocked string
}

// requirementLeadOption is one entry of the「所属线索」picker of a new
// requirement (PRD/SDD §24.7: every new requirement belongs to one lead).
type requirementLeadOption struct {
	ID    int64
	Label string
}

// loadRequirementLeadOptions lists the effective leads the doer may read,
// limited to the locked opportunity when the page came from one.
func loadRequirementLeadOptions(ctx *context.Context, input odm_service.RequirementInput, customers []*odm_model.Customer, projects []*odm_model.Project) bool {
	opts := odm_model.LeadListOptions{Page: 1, PageSize: 1000}
	if ctx.Data["ProjectLocked"] == true && input.ProjectID > 0 {
		opts.ProjectID = input.ProjectID
	}
	leads, _, err := odm_service.ListLeadsForUser(ctx, ctx.Doer, opts)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	customerNames := make(map[int64]string, len(customers))
	for _, customer := range customers {
		customerNames[customer.ID] = customer.CustomerName
	}
	projectNames := make(map[int64]string, len(projects))
	for _, project := range projects {
		projectNames[project.ID] = project.ProjectName
	}
	options := make([]*requirementLeadOption, 0, len(leads))
	for _, lead := range leads {
		if !odm_model.IsLeadEffectiveStatus(lead.Status) && lead.ID != input.LeadID {
			continue
		}
		label := lead.LeadCode + " · " + lead.Name
		if name := customerNames[lead.CustomerID]; name != "" {
			label += "（" + name
			if project := projectNames[lead.ProjectID]; project != "" {
				label += " / " + project
			}
			label += "）"
		}
		options = append(options, &requirementLeadOption{ID: lead.ID, Label: label})
	}
	ctx.Data["LeadOptions"] = options
	return true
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
		RequirementTypeID: item.RequirementTypeID, Priority: item.Priority, ExpectedCompletionDate: item.ExpectedCompletionDate(),
		SourceType: item.SourceType, SourceMailMessageID: item.SourceMailMessageID, SourceNote: item.SourceNote,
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
		setRequirementSaveError(ctx, err)
		renderRequirementFields(ctx, item, input, ownerName)
		return
	}
	ctx.Flash.Success("工作事项已更新")
	ctx.Redirect(fmt.Sprintf("%s/odm/work-items/%d", setting.AppSubURL, item.ID))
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
		TeamMemberIDs:         formProjectTeamIDs(ctx),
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
	brands, err := odm_service.ListProjectBrandOptions(ctx, item)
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
	ctx.Data["ProductCategories"] = odm_model.ProductCategories
	selected := map[string]bool{}
	source := input.ProductCategories
	if item != nil && len(source) == 0 {
		source = odm_model.SplitProductCategories(item.ProductCategories)
	}
	for _, category := range source {
		if category != "" {
			selected[category] = true
		}
	}
	ctx.Data["SelectedCategories"] = selected
	if item == nil {
		ctx.Data["ProjectTeamSelected"] = projectTeamPreselected(ctx, input.TeamMemberIDs)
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
	ctx.Flash.Success("机会点资料已更新")
	projectRedirect(ctx, id, "")
}

func ProjectTypes(ctx *context.Context) {
	types, err := odm_model.ListProjectTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"], ctx.Data["PageIsODMProjectTypes"] = "机会点类型", true
	ctx.Data["ProjectTypes"] = types
	ctx.HTML(http.StatusOK, templates.TplName("odm/project_types"))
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
	ctx.Redirect(setting.AppSubURL + "/odm/project-types")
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

// requirementPriorityOption is one option of the requirement priority select.
type requirementPriorityOption struct {
	Value string
	Label string
}

func requirementPriorityOptions() []requirementPriorityOption {
	options := make([]requirementPriorityOption, 0, len(odm_model.RequirementPriorities))
	for _, priority := range odm_model.RequirementPriorities {
		options = append(options, requirementPriorityOption{Value: priority, Label: odm_model.RequirementPriorityLabel(priority)})
	}
	return options
}

// applySourceLeadToRequirementInput loads the create-time lead, checks read
// permission, and takes customer and opportunity from it (PRD/SDD §24.7: the
// requirement belongs to the lead; the service validates the same rule). The
// lead is locked when the page was opened from a lead (GET ?lead_id=) or the
// locked form is posted back; otherwise the picker stays editable.
func applySourceLeadToRequirementInput(ctx *context.Context, input *odm_service.RequirementInput) bool {
	if input == nil || input.LeadID <= 0 {
		return true
	}
	lead, err := odm_service.GetReadableLead(ctx, ctx.Doer, input.LeadID)
	if err != nil {
		ctx.NotFound()
		return false
	}
	if ctx.Data["ProjectLocked"] == true && input.ProjectID > 0 && lead.ProjectID != input.ProjectID {
		ctx.NotFound()
		return false
	}
	locked := (ctx.Req.Method == http.MethodGet && ctx.FormString("choose_lead") != "1") || ctx.FormString("lead_locked") == "1"
	input.CustomerID = lead.CustomerID
	input.ProjectID = lead.ProjectID
	views := odm_service.DecorateLeads(ctx, ctx.Doer, []*odm_model.Lead{lead})
	if len(views) > 0 {
		ctx.Data["SourceLead"] = views[0]
	} else {
		ctx.Data["SourceLead"] = &odm_service.LeadView{Lead: lead}
	}
	ctx.Data["LeadLocked"] = locked
	return true
}

func requirementFillContext(ctx *context.Context, input odm_service.RequirementInput) *odm_service.SchemaFillContext {
	fill := &odm_service.SchemaFillContext{
		Doer: ctx.Doer,
		Requirement: &odm_model.ProjectRequirement{
			CustomerID: input.CustomerID, ProjectID: input.ProjectID, ProductVersionID: input.ProductVersionID,
			Title: input.Title, OwnerID: input.OwnerID, CreatedBy: ctx.Doer.ID,
		},
	}
	if input.LeadID > 0 {
		if lead, err := odm_service.GetReadableLead(ctx, ctx.Doer, input.LeadID); err == nil {
			fill.Lead = lead
		}
	}
	return fill
}
