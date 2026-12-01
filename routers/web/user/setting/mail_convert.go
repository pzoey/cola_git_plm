// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"net/http"
	"strconv"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	mail_service "gitea.dev/services/mail"
	odm_service "gitea.dev/services/odm"
)

func prepareMailConvert(ctx *context.Context, title string) bool {
	message, err := mail_service.Message(ctx, ctx.Doer.ID, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return false
	}
	customers, err := odm_service.FindCustomersForMail(ctx, message)
	if err != nil {
		mailFailure(ctx, err)
		return false
	}
	allCustomers, _, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{Status: "enabled", Page: 1, PageSize: 1000})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	mailData(ctx, title)
	if !prepareMailLeadOptions(ctx, customers) {
		return false
	}
	ctx.Data["MailMessage"] = message
	ctx.Data["MatchedCustomers"] = customers
	ctx.Data["Customers"] = allCustomers
	ctx.Data["UniqueCustomer"] = len(customers) == 1
	if len(customers) == 1 {
		ctx.Data["DefaultCustomerID"] = customers[0].ID
	}
	return true
}

// mailLeadOption is one entry of the「所属线索」picker: since PRD/SDD §24.7
// every new requirement, including one converted from mail, belongs to one
// lead, and its customer comes from that lead.
type mailLeadOption struct {
	ID      int64
	Label   string
	Matched bool
}

// prepareMailLeadOptions lists the effective leads the doer may read; leads
// of the customers matched by the sender address come first.
func prepareMailLeadOptions(ctx *context.Context, matched []*odm_model.Customer) bool {
	leads, _, err := odm_service.ListLeadsForUser(ctx, ctx.Doer, odm_model.LeadListOptions{Page: 1, PageSize: 1000})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	matchedIDs := make(map[int64]bool, len(matched))
	for _, customer := range matched {
		matchedIDs[customer.ID] = true
	}
	customerNames := make(map[int64]string)
	first := make([]*mailLeadOption, 0)
	rest := make([]*mailLeadOption, 0)
	for _, lead := range leads {
		if !odm_model.IsLeadEffectiveStatus(lead.Status) {
			continue
		}
		name, ok := customerNames[lead.CustomerID]
		if !ok {
			if customer, err := odm_model.GetCustomerByID(ctx, lead.CustomerID); err == nil {
				name = customer.CustomerName
			}
			customerNames[lead.CustomerID] = name
		}
		option := &mailLeadOption{ID: lead.ID, Label: lead.LeadCode + " · " + lead.Name, Matched: matchedIDs[lead.CustomerID]}
		if name != "" {
			option.Label += "（" + name + "）"
		}
		if option.Matched {
			first = append(first, option)
		} else {
			rest = append(rest, option)
		}
	}
	ctx.Data["LeadOptions"] = append(first, rest...)
	if len(first) == 1 {
		ctx.Data["DefaultLeadID"] = first[0].ID
	}
	return true
}

func MailToRequirement(ctx *context.Context) {
	if !prepareMailConvert(ctx, "转工作事项") {
		return
	}
	types, err := odm_model.ListRequirementTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["RequirementTypes"] = types
	msg, _ := mail_service.Message(ctx, ctx.Doer.ID, ctx.PathParamInt64("id"))
	if ctx.Data["FormTitle"] == nil {
		ctx.Data["FormTitle"] = odm_service.MailSubjectOrDefault(msg)
	}
	if ctx.Data["FormDescription"] == nil {
		ctx.Data["FormDescription"] = odm_service.MailBodyForRequirement(msg)
	}
	if ctx.Data["FormLeadID"] == nil {
		if id, ok := ctx.Data["DefaultLeadID"].(int64); ok {
			ctx.Data["FormLeadID"] = id
		} else {
			ctx.Data["FormLeadID"] = int64(0)
		}
	}
	if ctx.Data["FormOwnerName"] == nil {
		ctx.Data["FormOwnerName"] = ctx.Doer.Name
	}
	ctx.HTML(http.StatusOK, templates.TplName("user/settings/mail_to_requirement"))
}

func MailToRequirementPost(ctx *context.Context) {
	if !prepareMailConvert(ctx, "转工作事项") {
		return
	}
	types, err := odm_model.ListRequirementTypes(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["RequirementTypes"] = types
	msg, err := mail_service.Message(ctx, ctx.Doer.ID, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	title := ctx.FormTrim("title")
	description := ctx.FormTrim("description")
	leadID := ctx.FormInt64("lead_id")
	requirementType := ctx.FormTrim("requirement_type")
	ownerName := ctx.FormTrim("owner_name")
	ownerID, err := odm_service.ResolveBusinessOwner(ctx, ownerName, ctx.Doer.ID, 0)
	var item *odm_model.ProjectRequirement
	if err == nil {
		item, err = odm_service.CreateRequirementFromMail(ctx, ctx.Doer, msg.ID, odm_service.RequirementInput{
			LeadID:            leadID,
			Title:             title,
			Description:       description,
			DescriptionFormat: "plain",
			RequirementType:   requirementType,
			OwnerID:           ownerID,
			CreatedBy:         ctx.Doer.ID,
		})
	}
	if err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		ctx.Data["FormTitle"] = title
		ctx.Data["FormDescription"] = description
		ctx.Data["FormLeadID"] = leadID
		ctx.Data["FormRequirementType"] = requirementType
		ctx.Data["FormOwnerName"] = ownerName
		ctx.HTML(http.StatusOK, templates.TplName("user/settings/mail_to_requirement"))
		return
	}
	ctx.Flash.Success("已将邮件转为需求，原始邮件和处理状态均未改动。")
	ctx.Redirect(setting.AppSubURL + "/odm/work-items/" + strconv.FormatInt(item.ID, 10))
}

func prepareFollowupOptions(ctx *context.Context) bool {
	requirements, _, err := odm_service.ListProjectRequirementsForUser(ctx, ctx.Doer, odm_model.RequirementListOptions{Page: 1, PageSize: 1000})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	types, err := odm_model.ListRequirementFollowupTypes(ctx, true)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	ctx.Data["Requirements"] = requirements
	ctx.Data["RequirementFollowupTypes"] = types
	if ctx.Data["FormRequirementID"] == nil {
		ctx.Data["FormRequirementID"] = ctx.FormInt64("requirement_id")
	}
	if ctx.Data["FormFollowupTypeID"] == nil {
		ctx.Data["FormFollowupTypeID"] = ctx.FormInt64("followup_type_id")
	}
	if ctx.Data["FormStatusAfter"] == nil {
		status := ctx.FormTrim("status_after")
		if status == "" {
			status = odm_model.RequirementStatusActive
		}
		ctx.Data["FormStatusAfter"] = status
	}
	return true
}

func MailToFollowup(ctx *context.Context) {
	if !prepareMailConvert(ctx, "转工作事项跟进") {
		return
	}
	if !prepareFollowupOptions(ctx) {
		return
	}
	msg, err := mail_service.Message(ctx, ctx.Doer.ID, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	if ctx.Data["FormContent"] == nil {
		ctx.Data["FormContent"] = odm_service.MailBodyForRequirement(msg)
	}
	ctx.HTML(http.StatusOK, templates.TplName("user/settings/mail_to_followup"))
}

func MailToFollowupPost(ctx *context.Context) {
	if !prepareMailConvert(ctx, "转工作事项跟进") {
		return
	}
	if !prepareFollowupOptions(ctx) {
		return
	}
	msg, err := mail_service.Message(ctx, ctx.Doer.ID, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	requirementID := ctx.FormInt64("requirement_id")
	requirement, err := odm_model.GetProjectRequirementByID(ctx, requirementID)
	if err != nil {
		ctx.Data["ErrorMsg"] = "请选择有效工作事项"
		ctx.Data["FormContent"] = ctx.FormTrim("content")
		ctx.Data["FormRequirementID"] = requirementID
		ctx.Data["FormFollowupTypeID"] = ctx.FormInt64("followup_type_id")
		ctx.Data["FormStatusAfter"] = ctx.FormTrim("status_after")
		ctx.HTML(http.StatusOK, templates.TplName("user/settings/mail_to_followup"))
		return
	}
	if err := odm_service.EnsureCanReadRequirement(ctx, ctx.Doer, requirement); err != nil {
		ctx.NotFound()
		return
	}
	err = odm_service.AddRequirementFollowupFromMail(ctx, ctx.Doer, msg.ID, requirementID, ctx.FormInt64("followup_type_id"),
		ctx.FormTrim("contacted_at"), ctx.FormTrim("contact_person"), ctx.FormTrim("content"),
		ctx.FormTrim("next_step"), ctx.FormTrim("status_after"))
	if err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		ctx.Data["FormContent"] = ctx.FormTrim("content")
		ctx.Data["FormRequirementID"] = requirementID
		ctx.Data["FormFollowupTypeID"] = ctx.FormInt64("followup_type_id")
		ctx.Data["FormStatusAfter"] = ctx.FormTrim("status_after")
		ctx.HTML(http.StatusOK, templates.TplName("user/settings/mail_to_followup"))
		return
	}
	ctx.Flash.Success("已将邮件转为需求跟进，原始邮件和处理状态均未改动。")
	ctx.Redirect(setting.AppSubURL + "/odm/work-items/" + strconv.FormatInt(requirementID, 10))
}
