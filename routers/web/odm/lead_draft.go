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
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// T34 lead creation: a three-step private draft with the initial work items,
// submitted as one lead review sheet. Every entry uses the existing
// odm:lead:add button; no new button is registered.

const (
	tplLeadDraft     templates.TplName = "odm/lead_draft"
	tplLeadDraftItem templates.TplName = "odm/lead_draft_item"
)

func leadDraftPath(id int64, step int) string {
	path := setting.AppSubURL + "/odm/leads/drafts/" + strconv.FormatInt(id, 10)
	if step > 0 {
		path += "?step=" + strconv.Itoa(step)
	}
	return path
}

func leadDraftItemPath(id int64, key string) string {
	return setting.AppSubURL + "/odm/leads/drafts/" + strconv.FormatInt(id, 10) + "/items/" + url.PathEscape(key)
}

// leadDraftStepNames are the labels of the step navigation.
var leadDraftStepNames = []string{"基本信息", "客户需求与商务条款", "首批工作事项"}

// leadDraftSteps builds the data of the odm/components/step_nav component.
func leadDraftSteps(current int, draftID int64) []map[string]any {
	steps := make([]map[string]any, 0, len(leadDraftStepNames))
	for i, name := range leadDraftStepNames {
		n := i + 1
		state := "pending"
		switch {
		case n < current:
			state = "done"
		case n == current:
			state = "current"
		}
		step := map[string]any{"Index": n, "Title": name, "State": state}
		if draftID > 0 && n != current {
			step["Href"] = leadDraftPath(draftID, n)
		}
		steps = append(steps, step)
	}
	return steps
}

// LeadNew opens the creation page. Without an opportunity it only asks for
// one; with one it starts an unsaved draft on step 1.
func LeadNew(ctx *context.Context) {
	projectID := ctx.FormInt64("project_id")
	if projectID <= 0 {
		renderLeadDraftStart(ctx)
		return
	}
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	project, err := odm_model.GetProjectByID(ctx, projectID)
	if err != nil {
		ctx.NotFound()
		return
	}
	payload := &odm_service.LeadDraftPayload{Step: odm_service.LeadDraftStepBasics, OwnerID: ctx.Doer.ID}
	renderLeadDraft(ctx, &odm_service.LeadDraftView{Draft: &odm_model.LeadDraft{ProjectID: project.ID}, Payload: payload, Project: project}, odm_service.LeadDraftStepBasics, nil)
}

// LeadCreate is closed since T34: a lead is only created by submitting a
// lead draft for review. CreateLead itself is unchanged.
func LeadCreate(ctx *context.Context) {
	ctx.Flash.Error("线索需在创建页填写三步内容并提交线索评审，评审通过后生效")
	target := setting.AppSubURL + "/odm/leads/new"
	if projectID := ctx.FormInt64("project_id"); projectID > 0 {
		target += "?project_id=" + strconv.FormatInt(projectID, 10)
	}
	ctx.Redirect(target)
}

// renderLeadDraftStart asks for the opportunity of a new lead.
func renderLeadDraftStart(ctx *context.Context) {
	projects, _, err := odm_service.ListVisibleProjects(ctx, ctx.Doer, "", "", "", 1, 1000)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	choices := make([]*odm_model.Project, 0, len(projects))
	for _, project := range projects {
		allowed, err := odm_service.CanReadProject(ctx, ctx.Doer, project.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		if allowed && project.IsApproved && project.CustomerID > 0 {
			choices = append(choices, project)
		}
	}
	drafts, err := odm_service.ListLeadDraftsForUser(ctx, ctx.Doer, 0)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "创建线索"
	ctx.Data["PageIsODMLeads"] = true
	ctx.Data["DraftStart"] = true
	ctx.Data["Projects"] = choices
	ctx.Data["Drafts"] = drafts
	ctx.HTML(http.StatusOK, tplLeadDraft)
}

// renderLeadDraft shows one step of a draft.
func renderLeadDraft(ctx *context.Context, view *odm_service.LeadDraftView, step int, issues []odm_service.LeadDraftIssue) {
	if step < odm_service.LeadDraftStepBasics || step > odm_service.LeadDraftStepItems {
		step = odm_service.LeadDraftStepBasics
	}
	if view.Project == nil {
		ctx.NotFound()
		return
	}
	people, err := odm_service.ListProjectTeamPeople(ctx, view.Project, false)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if customer, err := odm_model.GetCustomerByID(ctx, view.Project.CustomerID); err == nil {
		ctx.Data["Customer"] = customer
	}
	if step == odm_service.LeadDraftStepItems {
		preview, err := odm_service.PreviewLeadDraft(ctx, view.Project, view.Payload)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["Preview"] = preview
		ctx.Data["ItemRows"] = leadDraftItemRows(ctx, view, people)
	}
	if view.Draft != nil && view.Draft.LeadID > 0 {
		if lead, err := odm_model.GetLeadByID(ctx, view.Draft.LeadID); err == nil {
			ctx.Data["DraftLead"] = lead
		}
	}
	ctx.Data["Title"] = "创建线索"
	ctx.Data["PageIsODMLeads"] = true
	ctx.Data["Draft"], ctx.Data["Payload"], ctx.Data["Project"] = view.Draft, view.Payload, view.Project
	ctx.Data["Step"] = step
	ctx.Data["Steps"] = leadDraftSteps(step, view.Draft.ID)
	ctx.Data["TeamPeople"] = people
	ctx.Data["ProductCategories"] = odm_model.ProductCategories
	ctx.Data["Issues"] = issues
	ctx.Data["Editable"] = view.Draft.ID == 0 || view.Draft.Status == odm_model.LeadDraftStatusDraft
	ctx.Data["StaleDays"] = odm_model.LeadDraftStaleDays
	ctx.Data["SubmitEnabled"] = step == odm_service.LeadDraftStepItems && view.Draft.ID > 0
	status := http.StatusOK
	if len(issues) > 0 {
		status = http.StatusUnprocessableEntity
	}
	ctx.HTML(status, tplLeadDraft)
}

type leadDraftItemRow struct {
	Item         *odm_service.LeadDraftItem
	CategoryName string
	OwnerName    string
	ProcessCount int
	Href         string
}

func leadDraftItemRows(ctx *context.Context, view *odm_service.LeadDraftView, people []odm_service.ProjectTeamPerson) []*leadDraftItemRow {
	names := map[int64]string{}
	for _, person := range people {
		names[person.ID] = person.Name
	}
	rows := make([]*leadDraftItemRow, 0, len(view.Payload.Items))
	for _, item := range view.Payload.Items {
		row := &leadDraftItemRow{Item: item, OwnerName: names[item.OwnerID], Href: leadDraftItemPath(view.Draft.ID, item.Key)}
		if typ, err := odm_model.GetRequirementTypeByID(ctx, item.RequirementTypeID); err == nil {
			row.CategoryName = typ.Name
		}
		if sel := odm_service.ReadRequirementProcessSelection(item.FormValues()); sel != nil {
			for _, input := range sel.Items {
				if input.Include {
					row.ProcessCount++
				}
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// readLeadDraftStep copies the posted fields of one step into the payload.
func readLeadDraftStep(ctx *context.Context, payload *odm_service.LeadDraftPayload, step int) {
	switch step {
	case odm_service.LeadDraftStepBasics:
		payload.Name = ctx.FormTrim("name")
		payload.OwnerID = ctx.FormInt64("owner_id")
		payload.ProductCategory = ctx.FormTrim("product_category")
	case odm_service.LeadDraftStepDemand:
		payload.CustomerDemand = ctx.FormTrim("customer_demand")
		payload.TargetMarket = ctx.FormTrim("target_market")
		payload.UsageScenario = ctx.FormTrim("usage_scenario")
		payload.CustomerTargetLaunchDate = ctx.FormTrim("customer_target_launch_date")
		payload.CustomerConstraints = ctx.FormTrim("customer_constraints")
		payload.ReferenceNote = ctx.FormTrim("reference_note")
		payload.TargetPriceNote = ctx.FormTrim("target_price_note")
		payload.QuantityNote = ctx.FormTrim("quantity_note")
		payload.ExpectedAmount = ctx.FormTrim("expected_amount")
		payload.ExpectedCloseAt = ctx.FormTrim("expected_close_at")
	}
}

// loadLeadDraft reads the draft of the path for its creator.
func loadLeadDraft(ctx *context.Context) *odm_service.LeadDraftView {
	view, err := odm_service.GetLeadDraftForUser(ctx, ctx.Doer, ctx.PathParamInt64("draft_id"))
	if err != nil || view.Project == nil {
		ctx.NotFound()
		return nil
	}
	if !requireProjectMembership(ctx, view.Project.ID) {
		return nil
	}
	return view
}

// LeadDraftList lists the user's open drafts.
func LeadDraftList(ctx *context.Context) {
	renderLeadDraftStart(ctx)
}

// LeadDraftEdit shows a saved draft on the requested step.
func LeadDraftEdit(ctx *context.Context) {
	view := loadLeadDraft(ctx)
	if view == nil {
		return
	}
	step := ctx.FormInt("step")
	if step == 0 {
		step = view.Payload.Step
	}
	renderLeadDraft(ctx, view, step, nil)
}

// LeadDraftSave saves the posted step (new draft on /odm/leads/drafts) and
// moves to the chosen step. "next" and "submit" check the step first.
func LeadDraftSave(ctx *context.Context) {
	var view *odm_service.LeadDraftView
	if ctx.PathParam("draft_id") == "" {
		projectID := ctx.FormInt64("project_id")
		if projectID <= 0 || !requireProjectMembership(ctx, projectID) {
			if projectID <= 0 {
				ctx.NotFound()
			}
			return
		}
		project, err := odm_model.GetProjectByID(ctx, projectID)
		if err != nil {
			ctx.NotFound()
			return
		}
		view = &odm_service.LeadDraftView{Draft: &odm_model.LeadDraft{ProjectID: projectID}, Payload: &odm_service.LeadDraftPayload{}, Project: project}
	} else if view = loadLeadDraft(ctx); view == nil {
		return
	}
	step := ctx.FormInt("step")
	if step < odm_service.LeadDraftStepBasics || step > odm_service.LeadDraftStepItems {
		step = odm_service.LeadDraftStepBasics
	}
	action := ctx.FormTrim("action")
	readLeadDraftStep(ctx, view.Payload, step)
	target := step
	switch {
	case action == "next" && step < odm_service.LeadDraftStepItems:
		target = step + 1
	case action == "prev" && step > odm_service.LeadDraftStepBasics:
		target = step - 1
	case strings.HasPrefix(action, "goto:"):
		if n, err := strconv.Atoi(strings.TrimPrefix(action, "goto:")); err == nil && n >= odm_service.LeadDraftStepBasics && n <= odm_service.LeadDraftStepItems {
			target = n
		}
	}
	var issues []odm_service.LeadDraftIssue
	if action == "next" || action == "submit" {
		issues = odm_service.ValidateLeadDraftStep(ctx, view.Project, view.Payload, step)
		if len(issues) > 0 {
			target = step
		}
	}
	view.Payload.Step = target
	draft, err := odm_service.SaveLeadDraft(ctx, ctx.Doer, view.Draft.ID, view.Project.ID, ctx.FormInt("version"), view.Payload)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		renderLeadDraft(ctx, view, step, nil)
		return
	}
	view.Draft = draft
	if len(issues) > 0 {
		renderLeadDraft(ctx, view, step, issues)
		return
	}
	if action == "submit" {
		leadDraftSubmit(ctx, view)
		return
	}
	if action == "save" {
		ctx.Flash.Success("草稿已保存")
	}
	ctx.Redirect(leadDraftPath(draft.ID, target))
}

// leadDraftSubmit submits the saved draft for lead review (T34.2) and opens
// the review sheet.
func leadDraftSubmit(ctx *context.Context, view *odm_service.LeadDraftView) {
	result, err := odm_service.SubmitLeadDraft(ctx, ctx.Doer, view.Draft.ID, view.Draft.Version)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		renderLeadDraft(ctx, view, odm_service.LeadDraftStepItems, nil)
		return
	}
	ctx.Flash.Success("线索评审已提交，等待机会点团队知悉并确认，再由机会点负责人审批")
	ctx.Redirect(fmt.Sprintf("%s/-/approvals/%d", setting.AppSubURL, result.InstanceID))
}

// LeadDraftDelete removes a draft that was never submitted.
func LeadDraftDelete(ctx *context.Context) {
	view := loadLeadDraft(ctx)
	if view == nil {
		return
	}
	if err := odm_service.DeleteLeadDraftForUser(ctx, ctx.Doer, view.Draft.ID); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(leadDraftPath(view.Draft.ID, 0))
		return
	}
	ctx.Flash.Success("草稿已删除")
	ctx.Redirect(setting.AppSubURL + "/odm/leads/drafts")
}

// LeadDraftItemEdit shows the editor of one initial work item; key "new"
// starts a new item. ?requirement_type_id= switches the category.
func LeadDraftItemEdit(ctx *context.Context) {
	view := loadLeadDraft(ctx)
	if view == nil {
		return
	}
	key := ctx.PathParam("key")
	item := view.Payload.Item(key)
	if item == nil {
		if key != "new" {
			ctx.NotFound()
			return
		}
		item = &odm_service.LeadDraftItem{Key: "new", OwnerID: view.Payload.OwnerID, Priority: odm_model.RequirementPriorityNormal}
	}
	if typeID := ctx.FormInt64("requirement_type_id"); typeID > 0 && typeID != item.RequirementTypeID {
		item.RequirementTypeID = typeID
		item.Form = nil
	}
	renderLeadDraftItem(ctx, view, item, nil, nil)
}

// LeadDraftItemSave saves the item into the draft, or only re-renders the
// editor for a newly chosen category (action=reload).
func LeadDraftItemSave(ctx *context.Context) {
	view := loadLeadDraft(ctx)
	if view == nil {
		return
	}
	if view.Draft.Status != odm_model.LeadDraftStatusDraft {
		ctx.Flash.Error("线索评审办理中或已通过，草稿不能修改")
		ctx.Redirect(leadDraftPath(view.Draft.ID, odm_service.LeadDraftStepItems))
		return
	}
	key := ctx.PathParam("key")
	existing := view.Payload.Item(key)
	if existing == nil && key != "new" {
		ctx.NotFound()
		return
	}
	posted := requirementPostedForm(ctx)
	item := &odm_service.LeadDraftItem{
		Key: key, Title: ctx.FormTrim("title"), RequirementTypeID: ctx.FormInt64("requirement_type_id"),
		OwnerID: ctx.FormInt64("owner_id"), Priority: ctx.FormTrim("priority"),
		ExpectedCompletionDate: ctx.FormTrim("expected_completion_date"),
		ExpectedResult:         ctx.FormTrim("expected_result"), AcceptanceCriteria: ctx.FormTrim("acceptance_criteria"),
		Description: ctx.FormTrim("description"),
	}
	previousType := ctx.FormInt64("previous_requirement_type_id")
	if ctx.FormTrim("action") == "reload" {
		// A new category starts with its own fields and action items.
		if previousType == item.RequirementTypeID {
			item.Form = leadDraftItemForm(posted, item.RequirementTypeID)
		}
		renderLeadDraftItem(ctx, view, item, nil, nil)
		return
	}
	item.Form = leadDraftItemForm(posted, item.RequirementTypeID)
	if msgs := odm_service.ValidateLeadDraftStep(ctx, view.Project, &odm_service.LeadDraftPayload{Items: []*odm_service.LeadDraftItem{item}}, odm_service.LeadDraftStepItems); len(msgs) > 0 {
		renderLeadDraftItem(ctx, view, item, msgs, nil)
		return
	}
	if key == "new" {
		item.Key = odm_service.NewLeadDraftItemKey(view.Payload)
		view.Payload.Items = append(view.Payload.Items, item)
	} else {
		*existing = *item
	}
	view.Payload.Step = odm_service.LeadDraftStepItems
	if _, err := odm_service.SaveLeadDraft(ctx, ctx.Doer, view.Draft.ID, view.Project.ID, ctx.FormInt("version"), view.Payload); err != nil {
		renderLeadDraftItem(ctx, view, item, nil, err)
		return
	}
	ctx.Flash.Success(fmt.Sprintf("工作事项「%s」已保存到草稿", item.Title))
	ctx.Redirect(leadDraftPath(view.Draft.ID, odm_service.LeadDraftStepItems))
}

// LeadDraftItemDelete removes one initial work item from the draft.
func LeadDraftItemDelete(ctx *context.Context) {
	view := loadLeadDraft(ctx)
	if view == nil {
		return
	}
	key := ctx.PathParam("key")
	kept := make([]*odm_service.LeadDraftItem, 0, len(view.Payload.Items))
	for _, item := range view.Payload.Items {
		if item.Key != key {
			kept = append(kept, item)
		}
	}
	view.Payload.Items = kept
	view.Payload.Step = odm_service.LeadDraftStepItems
	if _, err := odm_service.SaveLeadDraft(ctx, ctx.Doer, view.Draft.ID, view.Project.ID, ctx.FormInt("version"), view.Payload); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("工作事项已从草稿移除")
	}
	ctx.Redirect(leadDraftPath(view.Draft.ID, odm_service.LeadDraftStepItems))
}

// leadDraftItemForm keeps the category extension fields and the action item
// selection of the posted form.
func leadDraftItemForm(posted url.Values, categoryID int64) map[string][]string {
	form := map[string][]string{}
	if categoryID <= 0 {
		return form
	}
	prefix := odm_service.RequirementExtPrefix(categoryID)
	for key, values := range posted {
		if strings.HasPrefix(key, prefix) || strings.HasPrefix(key, "process.") {
			form[key] = append([]string(nil), values...)
		}
	}
	return form
}

// renderLeadDraftItem shows the item editor with the fields and action items
// of the chosen category, rendered on the server.
func renderLeadDraftItem(ctx *context.Context, view *odm_service.LeadDraftView, item *odm_service.LeadDraftItem, issues []odm_service.LeadDraftIssue, saveErr error) {
	types, err := odm_model.ListRequirementTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	active := make([]*odm_model.RequirementType, 0, len(types))
	var selected *odm_model.RequirementType
	for _, typ := range types {
		if typ.Status == "enabled" {
			active = append(active, typ)
			if typ.ID == item.RequirementTypeID {
				selected = typ
			}
		}
	}
	people, err := odm_service.ListProjectTeamPeople(ctx, view.Project, false)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	var fieldErrs odm_service.FieldErrors
	if saveErr != nil {
		ctx.Flash.Error(saveErr.Error(), true)
		errors.As(saveErr, &fieldErrs)
	}
	// Every enabled category is rendered; the page shows only the chosen one
	// and switches on the client, as the work item registration page does.
	var posted url.Values
	var postedProcess *odm_service.RequirementProcessSelection
	if len(item.Form) > 0 {
		posted = item.FormValues()
		postedProcess = odm_service.ReadRequirementProcessSelection(posted)
	}
	fill := &odm_service.SchemaFillContext{Doer: ctx.Doer, Requirement: &odm_model.ProjectRequirement{
		CustomerID: view.Project.CustomerID, ProjectID: view.Project.ID, Title: item.Title,
		OwnerID: item.OwnerID, CreatedBy: ctx.Doer.ID,
	}}
	sections, err := odm_service.RequirementExtFormsForNew(ctx, active, item.RequirementTypeID, posted, fieldErrs, fill)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	processSections, err := odm_service.BuildRequirementProcessForm(ctx, active, postedProcess)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	odm_service.FillProcessAssigneeDefaults(processSections, people, ctx.Doer.ID, item.OwnerID)
	ctx.Data["ExtSections"], ctx.Data["ProcessSections"] = sections, processSections
	if posted != nil {
		ctx.Data["ItemFormPosted"] = true
	}
	ctx.Data["Title"] = "首批工作事项"
	ctx.Data["PageIsODMLeads"] = true
	ctx.Data["Draft"], ctx.Data["Payload"], ctx.Data["Project"] = view.Draft, view.Payload, view.Project
	ctx.Data["Item"], ctx.Data["IsNewItem"] = item, item.Key == "new"
	ctx.Data["RequirementTypes"], ctx.Data["SelectedType"] = active, selected
	ctx.Data["TeamPeople"] = people
	ctx.Data["RequirementPriorities"] = requirementPriorityOptions()
	ctx.Data["Issues"] = issues
	ctx.Data["FormAction"] = leadDraftItemPath(view.Draft.ID, item.Key)
	status := http.StatusOK
	if len(issues) > 0 || saveErr != nil {
		status = http.StatusUnprocessableEntity
	}
	ctx.HTML(status, tplLeadDraftItem)
}
