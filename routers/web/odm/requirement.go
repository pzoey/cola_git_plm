// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"
	"strconv"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplRequirementList templates.TplName = "odm/requirement_list"
	tplRequirementNew templates.TplName = "odm/requirement_new"
	tplRequirementDetail templates.TplName = "odm/requirement_detail"
)

func RequirementList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 { page = 1 }
	keyword := ctx.FormTrim("q")
	status := ctx.FormTrim("status")
	if status != "" && status != odm_model.RequirementStatusOpen && status != odm_model.RequirementStatusActive && status != odm_model.RequirementStatusClosed { status = "" }
	items, total, err := odm_model.ListProjectRequirements(ctx, odm_model.RequirementListOptions{Keyword: keyword, Status: status, UserID: ctx.Doer.ID, Page: page, PageSize: 20})
	if err != nil { ctx.ServerErrorAuto(err); return }
	ctx.Data["Title"] = "需求库"
	ctx.Data["PageIsODMRequirements"] = true
	ctx.Data["Requirements"] = items
	ctx.Data["Keyword"] = keyword
	ctx.Data["Status"] = status
	ctx.Data["Total"] = total
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).TotalCount(total).PerPageLimit(20).CurPage(page).Build()
	ctx.HTML(http.StatusOK, tplRequirementList)
}

func RequirementNew(ctx *context.Context) {
	customers, _, err := odm_service.ListCustomers(ctx, odm_model.CustomerListOptions{Status: "enabled", Page: 1, PageSize: 1000})
	if err != nil { ctx.ServerErrorAuto(err); return }
	projects, _, err := odm_model.ListProjectsForUser(ctx, ctx.Doer.ID, "", "", "", 1, 1000)
	if err != nil { ctx.ServerErrorAuto(err); return }
	ctx.Data["Title"] = "登记客户需求"
	ctx.Data["PageIsODMRequirements"] = true
	ctx.Data["Customers"] = customers
	ctx.Data["Projects"] = projects
	ctx.Data["DefaultOwnerID"] = ctx.Doer.ID
	ctx.Data["DefaultOwnerName"] = ctx.Doer.Name
	ctx.HTML(http.StatusOK, tplRequirementNew)
}

func RequirementCreate(ctx *context.Context) {
	projectID := ctx.FormInt64("project_id")
	if projectID > 0 {
		allowed, err := odm_service.CanReadProject(ctx, ctx.Doer, projectID)
		if err != nil { ctx.ServerErrorAuto(err); return }
		if !allowed { ctx.NotFound(); return }
	}
	item, err := odm_service.CreateRequirement(ctx, odm_service.RequirementInput{
		CustomerID: ctx.FormInt64("customer_id"), ProjectID: projectID,
		Title: ctx.FormTrim("title"), Description: ctx.FormTrim("description"),
		ExpectedResult: ctx.FormTrim("expected_result"), AcceptanceCriteria: ctx.FormTrim("acceptance_criteria"),
		RequirementType: ctx.FormTrim("requirement_type"), OwnerID: ctx.Doer.ID, CreatedBy: ctx.Doer.ID,
	})
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/odm/requirements/new")
		return
	}
	ctx.Flash.Success("客户需求已登记")
	ctx.Redirect(setting.AppSubURL + "/odm/requirements/" + strconv.FormatInt(item.ID, 10))
}

func RequirementDetail(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	item, err := odm_model.GetProjectRequirementByID(ctx, id)
	if err != nil { ctx.NotFound(); return }
	if item.ProjectID > 0 {
		allowed, err := odm_service.CanReadProject(ctx, ctx.Doer, item.ProjectID)
		if err != nil { ctx.ServerErrorAuto(err); return }
		if !allowed { ctx.NotFound(); return }
	} else if item.OwnerID != ctx.Doer.ID && item.CreatedBy != ctx.Doer.ID {
		ctx.NotFound()
		return
	}
	customer, err := odm_service.GetCustomer(ctx, item.CustomerID)
	if err != nil { ctx.ServerErrorAuto(err); return }
	followups, err := odm_model.ListRequirementFollowups(ctx, item.ID)
	if err != nil { ctx.ServerErrorAuto(err); return }
	confirmations, err := odm_model.ListRequirementConfirmations(ctx, item.ID)
	if err != nil { ctx.ServerErrorAuto(err); return }
	var project *odm_model.Project
	if item.ProjectID > 0 {
		project, err = odm_model.GetProjectByID(ctx, item.ProjectID)
		if err != nil { ctx.ServerErrorAuto(err); return }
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
	ctx.Data["RequirementOwnerName"] = ownerName
	ctx.Data["Title"] = item.Title
	ctx.Data["PageIsODMRequirements"] = true
	ctx.Data["Requirement"] = item
	ctx.Data["Customer"] = customer
	ctx.Data["Project"] = project
	ctx.Data["Followups"] = followups
	ctx.Data["Confirmations"] = confirmations
	ctx.HTML(http.StatusOK, tplRequirementDetail)
}

func RequirementFollowupCreate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	item, err := odm_model.GetProjectRequirementByID(ctx, id)
	if err != nil { ctx.NotFound(); return }
	if item.ProjectID > 0 {
		allowed, err := odm_service.CanReadProject(ctx, ctx.Doer, item.ProjectID)
		if err != nil { ctx.ServerErrorAuto(err); return }
		if !allowed { ctx.NotFound(); return }
	} else if item.OwnerID != ctx.Doer.ID && item.CreatedBy != ctx.Doer.ID {
		ctx.NotFound()
		return
	}
	err = odm_service.AddRequirementFollowup(ctx, id, ctx.Doer.ID, ctx.FormTrim("contacted_at"),
		ctx.FormTrim("contact_person"), ctx.FormTrim("content"), ctx.FormTrim("next_step"))
	if err != nil { ctx.Flash.Error(err.Error()) } else { ctx.Flash.Success("需求跟进已记录") }
	ctx.Redirect(setting.AppSubURL + "/odm/requirements/" + strconv.FormatInt(id, 10))
}

func RequirementStatusUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	item, err := odm_model.GetProjectRequirementByID(ctx, id)
	if err != nil { ctx.NotFound(); return }
	if item.ProjectID > 0 {
		allowed, err := odm_service.CanReadProject(ctx, ctx.Doer, item.ProjectID)
		if err != nil { ctx.ServerErrorAuto(err); return }
		if !allowed { ctx.NotFound(); return }
	} else if item.OwnerID != ctx.Doer.ID && item.CreatedBy != ctx.Doer.ID {
		ctx.NotFound()
		return
	}
	if err := odm_service.ChangeRequirementStatus(ctx, id, ctx.FormTrim("status")); err != nil {
		ctx.Flash.Error(err.Error())
	} else { ctx.Flash.Success("需求状态已更新") }
	ctx.Redirect(setting.AppSubURL + "/odm/requirements/" + strconv.FormatInt(id, 10))
}
