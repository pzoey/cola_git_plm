// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"time"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplRequirementList   templates.TplName = "odm/requirement_list"
	tplRequirementNew    templates.TplName = "odm/requirement_new"
	tplRequirementDetail templates.TplName = "odm/requirement_detail"
)

func RequirementList(ctx *context.Context) {
	page := listPageNum(ctx, "page")
	pageSize := resolveListPageSize(ctx, "requirement")
	keyword := ctx.FormTrim("q")
	// 工作事项状态改用列头筛选（旧的 status 下拉已移除）。
	grid := requirementGrid(ctx)
	items, total, err := odm_service.ListProjectRequirementsForUser(ctx, ctx.Doer, odm_model.RequirementListOptions{
		Keyword: keyword, Page: page, PageSize: pageSize, ListSpec: grid.Spec(),
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	rows, ok := requirementListRows(ctx, items)
	if !ok {
		return
	}
	ctx.Data["Title"] = "工作事项"
	ctx.Data["PageIsODMRequirements"] = true
	ctx.Data["Requirements"] = rows
	ctx.Data["Keyword"] = keyword
	ctx.Data["Total"] = total
	publishListPager(ctx, "requirement", total, page, pageSize)
	batch := publishListBatch(ctx, "requirement", "/odm/work-items")
	publishListToolbar(ctx, requirementToolbar, grid, batch)
	rememberListQuery(ctx, "/odm/work-items", listReturnCookieWorkItems)
	ctx.HTML(http.StatusOK, tplRequirementList)
}

// requirementListRow is one row of the requirement list with its customer
// name and its lead (T16: the list traces each requirement to its lead).
type requirementListRow struct {
	*odm_model.ProjectRequirement
	CustomerName string
	LeadID       int64
	LeadCode     string
	LeadName     string
	LeadCount    int
}

func requirementListRows(ctx *context.Context, items []*odm_model.ProjectRequirement) ([]*requirementListRow, bool) {
	customerNames := make(map[int64]string)
	rows := make([]*requirementListRow, 0, len(items))
	for _, item := range items {
		row := &requirementListRow{ProjectRequirement: item}
		if item.CustomerID > 0 {
			name, seen := customerNames[item.CustomerID]
			if !seen {
				if customer, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, item.CustomerID); err == nil {
					name = customer.CustomerName
				}
				customerNames[item.CustomerID] = name
			}
			row.CustomerName = name
		}
		leads, _, err := odm_service.ListLeadsForUser(ctx, ctx.Doer, odm_model.LeadListOptions{RequirementID: item.ID, Page: 1, PageSize: 50})
		if err != nil {
			ctx.ServerErrorAuto(err)
			return nil, false
		}
		row.LeadCount = len(leads)
		if len(leads) > 0 {
			row.LeadID, row.LeadCode, row.LeadName = leads[0].ID, leads[0].LeadCode, leads[0].Name
		}
		rows = append(rows, row)
	}
	return rows, true
}

func RequirementNew(ctx *context.Context) {
	input := odm_service.RequirementInput{
		OwnerID: ctx.Doer.ID, RequirementTypeID: ctx.FormInt64("requirement_type_id"), LeadID: ctx.FormInt64("lead_id"),
		Nature: ctx.FormTrim("nature"), SourceRequirementID: ctx.FormInt64("source_requirement_id"),
	}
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
		ctx.Data["ProjectLocked"] = true
	}
	if !applySourceLeadToRequirementInput(ctx, &input) {
		return
	}
	renderRequirementFields(ctx, nil, input, ctx.Doer.Name)
}

func RequirementCreate(ctx *context.Context) {
	files, removeIDs, ok := readRequirementUploads(ctx)
	if !ok {
		return
	}
	input := readRequirementFields(ctx)
	if !applySourceLeadToRequirementInput(ctx, &input) {
		return
	}
	if input.ProjectID > 0 {
		if !requireProjectMembership(ctx, input.ProjectID) {
			return
		}
	}
	ownerName := ctx.FormTrim("owner_name")
	ownerID, err := odm_service.ResolveBusinessOwner(ctx, ownerName, ctx.Doer.ID, 0)
	var item *odm_model.ProjectRequirement
	if err == nil && input.ProductVersionID > 0 {
		err = odm_service.EnsureUserCanReadProductVersion(ctx, ctx.Doer, input.ProductVersionID)
	}
	if err == nil {
		input.OwnerID = ownerID
		// The registration page requires the expected completion date and an
		// owner from the lead's opportunity team, as the lead draft does.
		// Other callers of CreateRequirement keep their own rules.
		if input.LeadID > 0 {
			err = odm_service.ValidateRegisteredRequirement(ctx, input)
		}
	}
	if err == nil {
		item, err = odm_service.SaveRequirementContent(ctx, ctx.Doer, 0, input, files, removeIDs)
	}
	if err != nil {
		setRequirementSaveError(ctx, err)
		if ctx.FormString("project_locked") == "1" {
			ctx.Data["ProjectLocked"] = true
		}
		renderRequirementFields(ctx, nil, input, ownerName)
		return
	}
	reportApprovalStatus(ctx, "工作事项已登记", item.IsApproved)
	ctx.Redirect(setting.AppSubURL + "/odm/work-items/" + strconv.FormatInt(item.ID, 10))
}

func RequirementDetail(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	item, err := odm_model.GetProjectRequirementByID(ctx, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	if err := odm_service.EnsureCanReadRequirement(ctx, ctx.Doer, item); err != nil {
		ctx.NotFound()
		return
	}
	assignListReturnURL(ctx, "/odm/work-items", listReturnCookieWorkItems)
	if item.ProjectID > 0 {
		allowed, err := odm_service.CanReadProject(ctx, ctx.Doer, item.ProjectID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		if !allowed {
			ctx.NotFound()
			return
		}
	} else if item.OwnerID != ctx.Doer.ID && item.CreatedBy != ctx.Doer.ID {
		ctx.NotFound()
		return
	}
	customer, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, item.CustomerID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	tab := normalizeRequirementTab(ctx.FormTrim("tab"))
	page := listPageNum(ctx, "page")
	pageSize := resolveListPageSize(ctx, "requirement_detail")
	followupTypes, err := odm_model.ListRequirementFollowupTypes(ctx, true)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	var project *odm_model.Project
	if item.ProjectID > 0 {
		project, err = odm_model.GetProjectByID(ctx, item.ProjectID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
	}
	ownerName := ""
	if item.OwnerID > 0 {
		owner, ownerErr := user_model.GetUserByID(ctx, item.OwnerID)
		if ownerErr == nil {
			ownerName = owner.Name
			if owner.FullName != "" {
				ownerName = owner.FullName
			}
		}
	}
	if item.ProductVersionID > 0 {
		allowed, accessErr := odm_service.CanReadProductVersionData(ctx, ctx.Doer, item.ProductVersionID)
		if accessErr != nil {
			ctx.ServerErrorAuto(accessErr)
			return
		}
		if allowed {
			if version, err := odm_model.GetProductVersionByID(ctx, item.ProductVersionID); err == nil {
				ctx.Data["RequirementVersion"] = version
			}
		}
	}
	attachments, err := odm_service.RequirementAttachmentsForDisplay(ctx, item.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	leads, _, err := odm_service.ListLeadsForUser(ctx, ctx.Doer, odm_model.LeadListOptions{RequirementID: item.ID, Page: 1, PageSize: 50})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	leadViews := odm_service.DecorateLeads(ctx, ctx.Doer, leads)
	ctx.Data["RequirementAttachments"] = attachments
	ctx.Data["RequirementDescriptionHTML"] = template.HTML(odm_service.RequirementDescriptionForDisplay(item.Description, item.DescriptionFormat))
	ctx.Data["RequirementOwnerName"] = ownerName
	ctx.Data["Title"] = item.Title
	ctx.Data["PageIsODMRequirements"] = true
	ctx.Data["Requirement"] = item
	assignBusinessExecutionTasks(ctx, odm_service.TaskExecutionRef{Object: "requirement", ID: item.ID})
	ctx.Data["Customer"] = customer
	ctx.Data["Project"] = project
	ctx.Data["RequirementFollowupTypes"] = followupTypes
	ctx.Data["Leads"] = leadViews
	ctx.Data["LeadRows"], ctx.Data["LeadPager"] = paginateList(ctx, "requirement_detail", "lead_page", leadViews)
	if len(leadViews) > 0 {
		// The lead shown in the header and side column (PRD/SDD §24.7).
		ctx.Data["PrimaryLead"] = leadViews[0]
	}
	ctx.Data["RequirementSourceLabel"] = odm_model.RequirementSourceLabel(item.SourceType)
	if item.RequirementTypeID > 0 {
		if category, err := odm_model.GetRequirementTypeByID(ctx, item.RequirementTypeID); err == nil {
			ctx.Data["RequirementCategory"] = category
		}
	}
	ctx.Data["RequirementExt"] = odm_service.RequirementExtForDisplay(ctx, item)
	heritage, err := odm_service.LoadRequirementHeritage(ctx, ctx.Doer, item)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["RequirementHeritage"] = heritage
	if heritage != nil && heritage.IsChange {
		ctx.Data["SkippedItems"], ctx.Data["SkippedPager"] = paginateList(ctx, "requirement_detail", "skipped_page", heritage.Skipped)
	}
	approval, err := odm_service.BusinessApprovalStatus(ctx, "requirement", item.ID, item.IsApproved)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["RequirementApproval"] = approval
	// T16: the same check that gates release, shown once on the overview.
	releaseApproved, err := odm_service.IsRequirementApprovedForRelease(ctx, item)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["RequirementReleaseApproved"] = releaseApproved
	changes, err := odm_service.ListRequirementChanges(ctx, item.ID, 20)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["RequirementChanges"] = changes
	taskTotal, err := odm_service.CountRequirementTasks(ctx, item.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	_, followupTotal, err := odm_model.ListRequirementFollowupsPage(ctx, item.ID, 1, 1)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	var activeTotal int64
	switch tab {
	case requirementTabTasks:
		tasks, total, err := odm_service.ListRequirementTasksPage(ctx, ctx.Doer, item, page, pageSize)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["RequirementTasks"] = tasks
		ctx.Data["RequirementTaskSources"] = requirementTaskSources(ctx, tasks)
		activeTotal = total
	case requirementTabLeads:
		linkableLeads, err := odm_service.ListLinkableLeadsForRequirement(ctx, ctx.Doer, item)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["LinkableLeads"] = linkableLeads
	case requirementTabFollowups:
		followups, total, err := odm_model.ListRequirementFollowupsPage(ctx, item.ID, page, pageSize)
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
		ctx.Data["Followups"] = followups
		activeTotal = total
	}
	ctx.Data["ActiveTab"] = tab
	ctx.Data["TaskTotal"] = taskTotal
	ctx.Data["FollowupTotal"] = followupTotal
	ctx.Data["LeadTotal"] = len(leadViews)
	ctx.Data["Link"] = requirementPath(item.ID)
	publishListPager(ctx, "requirement_detail", activeTotal, page, pageSize)
	ctx.Data["CanAddRequirementTask"] = item.Status != odm_model.RequirementStatusClosed
	if item.Status != odm_model.RequirementStatusClosed && ctx.Data["CanAddRequirementTask"] == true {
		if err := loadRequirementTaskModal(ctx, item); err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
	}
	agendaItems, err := odm_service.ListRequirementTasks(ctx, ctx.Doer, item)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	agendaTasks := odm_service.ProjectTasksFromRequirementTasks(agendaItems)
	assignDetailAgenda(ctx, odm_service.TodoItemsFromTasks(agendaTasks, time.Now()),
		append(odm_service.CalendarEventsFromTasks(agendaTasks), odm_service.CalendarEventsFromRequirements([]*odm_model.ProjectRequirement{item})...),
		requirementPath(item.ID)+"?tab="+tab+"&")
	ctx.HTML(http.StatusOK, tplRequirementDetail)
}

// requirementTaskSourceView is the BOM source and material inquiry of one
// row on the requirement's action item tab (T09/T16). It does not embed a
// model pointer.
type requirementTaskSourceView struct {
	MaterialID    int64
	MaterialLabel string
	Lines         []*requirementTaskSourceLine
	InquiryID     int64
	InquiryCode   string
	InquiryStatus string
	InquiryURL    string
}

// requirementTaskSourceLine is one BOM line of a task source. BOMURL points
// at the line on the product BOM tab; it has no anchor when the line was
// removed and is empty when the version cannot be read.
type requirementTaskSourceLine struct {
	VersionLabel string
	Quantity     string
	Unit         string
	Readable     bool
	Removed      bool
	BOMURL       string
}

// requirementTaskSources reads the BOM source of the tasks on the current
// page that were generated from requirement.bom (source bom or material),
// with the existing GetTaskSourceMaterial.
func requirementTaskSources(ctx *context.Context, tasks []*odm_service.RequirementTaskItem) map[int64]*requirementTaskSourceView {
	sources := make(map[int64]*requirementTaskSourceView)
	for _, item := range tasks {
		if item == nil || item.ProjectTaskItem == nil || item.ProjectTaskItem.ProjectTask == nil {
			continue
		}
		task := item.ProjectTaskItem.ProjectTask
		if task.SourceObject != odm_service.FillObjectBOM && task.SourceObject != odm_service.FillObjectMaterial {
			continue
		}
		material := odm_service.GetTaskSourceMaterial(ctx, ctx.Doer, task)
		if material == nil {
			continue
		}
		view := &requirementTaskSourceView{MaterialID: material.MaterialID, Lines: []*requirementTaskSourceLine{}}
		switch {
		case material.MaterialName != "":
			view.MaterialLabel = material.MaterialName
		case material.MaterialCode != "":
			view.MaterialLabel = material.MaterialCode
		default:
			view.MaterialLabel = fmt.Sprintf("物料 #%d", material.MaterialID)
		}
		for _, line := range material.Lines {
			if line == nil {
				continue
			}
			row := &requirementTaskSourceLine{
				VersionLabel: line.VersionLabel, Quantity: line.Quantity, Unit: line.Unit,
				Readable: line.VersionReadable, Removed: line.Removed,
			}
			if line.VersionReadable && line.ProductID > 0 && line.VersionID > 0 {
				row.BOMURL = fmt.Sprintf("%s/odm/products/%d?version_id=%d&tab=bom", setting.AppSubURL, line.ProductID, line.VersionID)
				if !line.Removed && line.BOMID > 0 {
					row.BOMURL += fmt.Sprintf("#odm-bom-line-%d", line.BOMID)
				}
			}
			view.Lines = append(view.Lines, row)
		}
		if material.Inquiry != nil {
			view.InquiryID = material.Inquiry.ID
			view.InquiryCode = material.Inquiry.InquiryCode
			view.InquiryStatus = material.Inquiry.StatusLabel()
			view.InquiryURL = fmt.Sprintf("%s/odm/inquiries/%d?from=task&task_id=%d", setting.AppSubURL, material.Inquiry.ID, task.ID)
		} else if task.MaterialInquiryID > 0 {
			view.InquiryID = task.MaterialInquiryID
		}
		sources[task.ID] = view
	}
	return sources
}

// Requirement detail tabs (T16, same pattern as the lead detail).
const (
	requirementTabContent   = "content"
	requirementTabTasks     = "tasks"
	requirementTabLeads     = "leads"
	requirementTabFollowups = "followups"
	requirementTabChanges   = "changes"
)

func normalizeRequirementTab(tab string) string {
	switch tab {
	case requirementTabTasks, requirementTabLeads, requirementTabFollowups, requirementTabChanges:
		return tab
	default:
		return requirementTabContent
	}
}

func requirementPath(id int64) string {
	return setting.AppSubURL + "/odm/work-items/" + strconv.FormatInt(id, 10)
}

func RequirementFollowupCreate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	item, err := odm_model.GetProjectRequirementByID(ctx, id)
	if err != nil {
		ctx.NotFound()
		return
	}
	if err := odm_service.EnsureCanReadRequirement(ctx, ctx.Doer, item); err != nil {
		ctx.NotFound()
		return
	}
	if item.ProjectID > 0 {
		allowed, err := odm_service.CanReadProject(ctx, ctx.Doer, item.ProjectID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		if !allowed {
			ctx.NotFound()
			return
		}
	} else if item.OwnerID != ctx.Doer.ID && item.CreatedBy != ctx.Doer.ID {
		ctx.NotFound()
		return
	}
	err = odm_service.AddRequirementFollowup(ctx, id, ctx.Doer.ID, ctx.FormInt64("followup_type_id"),
		ctx.FormTrim("contacted_at"), ctx.FormTrim("contact_person"), ctx.FormTrim("content"),
		ctx.FormTrim("next_step"), ctx.FormTrim("status_after"))
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("工作事项跟进已记录")
	}
	ctx.Redirect(requirementPath(id) + "?tab=" + requirementTabFollowups)
}

// RequirementLeadLink links a lead of the same customer to the requirement.
func RequirementLeadLink(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if err := odm_service.LinkRequirementToLead(ctx, ctx.Doer, id, ctx.FormInt64("lead_id")); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("工作事项已归属该线索")
	}
	ctx.Redirect(requirementPath(id) + "?tab=" + requirementTabLeads)
}

// RequirementLeadUnlink removes the link between the requirement and a lead.
func RequirementLeadUnlink(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if err := odm_service.UnlinkRequirementFromLead(ctx, ctx.Doer, id, ctx.PathParamInt64("lead_id")); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("已解除与线索的关联")
	}
	ctx.Redirect(requirementPath(id) + "?tab=" + requirementTabLeads)
}
