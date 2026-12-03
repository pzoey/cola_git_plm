// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v1

import (
	"fmt"
	"net/http"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	webctx "gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func colaPageSize(ctx *webctx.APIContext) int {
	n := ctx.FormInt("page_size")
	if n <= 0 { return 20 }
	return min(n, 100)
}

func colaDetailURL(kind string, id int64) string {
	return fmt.Sprintf("%sodm/%s/%d", setting.AppURL, kind, id)
}

// colaCustomerSummary keeps the public contact_name/contact_email keys; they
// now come from the customer's primary contact (empty when it has none).
func colaCustomerSummary(row *odm_model.Customer) map[string]any {
	contactName, contactEmail := "", ""
	if row.PrimaryContact != nil {
		contactName, contactEmail = row.PrimaryContact.Name, row.PrimaryContact.Email
	}
	return map[string]any{"id":row.ID, "code":row.CustomerCode, "name":row.CustomerName,
		"customer_code":row.CustomerCode, "customer_name":row.CustomerName,
		"contact_name":contactName, "contact_email":contactEmail,
		"status":row.Status, "owner_id":row.OwnerID, "url":colaDetailURL("customers", row.ID)}
}

// Customer read visibility currently matches the authenticated web customer library.
// Owner/team management is admin-only; it is not a read visibility grant in PLM.
func colaSearchCustomers(ctx *webctx.APIContext) {
	if ctx.Req.URL.Query().Has("email") && strings.TrimSpace(ctx.FormString("email")) == "" {
		ctx.APIError(http.StatusBadRequest, "联系人邮箱不能为空，请使用 search_customers 按名称搜索")
		return
	}
	page, size := colaPage(ctx), colaPageSize(ctx)
	rows, total, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{
		Keyword:ctx.FormString("q"), Code:ctx.FormString("code"), Name:ctx.FormString("name"),
		ContactName:ctx.FormString("contact_name"), ContactEmail:colaContactEmail(ctx),
		Status:ctx.FormString("status"), Page:page, PageSize:size,
	})
	if err != nil { ctx.APIErrorInternal(err); return }
	items := make([]map[string]any, 0, len(rows))
	for _, row := range rows { items = append(items, colaCustomerSummary(row)) }
	ctx.JSON(http.StatusOK, map[string]any{"items":items,"total":total,"page":page,"page_size":size})
}

func colaCustomerDetail(ctx *webctx.APIContext) {
	row, err := odm_service.GetCustomerForUser(ctx, ctx.Doer, ctx.PathParamInt64("id"))
	if err != nil { ctx.APIErrorNotFound(); return }
	contacts, err := odm_service.ListCustomerContacts(ctx, row.ID)
	if err != nil { ctx.APIErrorInternal(err); return }
	for _, contact := range contacts {
		if contact.IsPrimary { row.PrimaryContact = contact; break }
	}
	result := colaCustomerSummary(row)
	items := make([]map[string]any, 0, len(contacts))
	for _, contact := range contacts {
		items = append(items, map[string]any{"id":contact.ID, "name":contact.Name, "email":contact.Email,
			"phone":contact.Phone, "title":contact.Title, "is_primary":contact.IsPrimary})
	}
	result["contacts"] = items
	ctx.JSON(http.StatusOK, result)
}

func colaProjectSummary(row *odm_model.Project) map[string]any {
	return map[string]any{"id":row.ID,"code":row.ProjectCode,"name":row.ProjectName,
		"customer_id":row.CustomerID,"customer_name":row.CustomerName,"status":row.ProjectStatus,
		"state":row.ProjectState,"stage":row.ProjectStage,"owner_id":row.OwnerID,"url":colaDetailURL("projects",row.ID)}
}

func colaSearchProjects(ctx *webctx.APIContext) {
	page, size := colaPage(ctx), colaPageSize(ctx)
	rows, total, err := odm_service.ListVisibleProjects(ctx, ctx.Doer, ctx.FormString("q"), ctx.FormString("status"), "", page, size, ctx.FormInt64("customer_id"))
	if err != nil { ctx.APIErrorInternal(err); return }
	items := make([]map[string]any,0,len(rows))
	for _, row := range rows { items = append(items,colaProjectSummary(row)) }
	ctx.JSON(http.StatusOK,map[string]any{"items":items,"total":total,"page":page,"page_size":size})
}

func colaProjectDetail(ctx *webctx.APIContext) {
	id := ctx.PathParamInt64("id")
	allowed, err := odm_service.CanReadProject(ctx,ctx.Doer,id)
	if err != nil { ctx.APIErrorInternal(err); return }
	if !allowed { ctx.APIErrorNotFound(); return }
	row, err := odm_model.GetProjectByID(ctx,id)
	if err != nil { ctx.APIErrorNotFound(); return }
	item := colaProjectSummary(row)
	item["description"] = row.Description
	ctx.JSON(http.StatusOK,item)
}

func colaSearchRequirements(ctx *webctx.APIContext) {
	page, size := colaPage(ctx),colaPageSize(ctx)
	rows,total,err := odm_service.ListProjectRequirementsForUser(ctx, ctx.Doer, odm_model.RequirementListOptions{
		Keyword:ctx.FormString("q"),CustomerID:ctx.FormInt64("customer_id"),Status:strings.TrimSpace(ctx.FormString("status")),
		ProjectID:ctx.FormInt64("project_id"),UserID:ctx.Doer.ID,Page:page,PageSize:size,
	})
	if err != nil { ctx.APIErrorInternal(err); return }
	items := make([]map[string]any,0,len(rows))
	for _, row := range rows { items = append(items,colaRequirementSummary(row)) }
	ctx.JSON(http.StatusOK,map[string]any{"items":items,"total":total,"page":page,"page_size":size})
}

func colaRequirementTypes(ctx *webctx.APIContext) {
	rows,err := odm_model.ListRequirementTypes(ctx)
	if err != nil { ctx.APIErrorInternal(err); return }
	items := make([]map[string]any,0,len(rows))
	for _,row := range rows {
		if row.Status == "enabled" { items = append(items,map[string]any{"id":row.ID,"name":row.Name,"description":row.Description,"status":row.Status}) }
	}
	ctx.JSON(http.StatusOK,items)
}

func colaFollowupTypes(ctx *webctx.APIContext) {
	rows,err := odm_model.ListRequirementFollowupTypes(ctx,true)
	if err != nil { ctx.APIErrorInternal(err); return }
	items := make([]map[string]any,0,len(rows))
	for _,row := range rows { items = append(items,map[string]any{"id":row.ID,"name":row.Name,"description":row.Description,"status":row.Status}) }
	ctx.JSON(http.StatusOK,items)
}

// Preserve find_customer_by_email's existing public MCP argument.
func colaContactEmail(ctx *webctx.APIContext) string {
	if value := strings.TrimSpace(ctx.FormString("contact_email")); value != "" { return value }
	return strings.TrimSpace(ctx.FormString("email"))
}
