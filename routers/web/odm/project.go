// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"

	"github.com/google/uuid"
)

const (
	tplProjectList   templates.TplName = "odm/project_list"
	tplProjectNew    templates.TplName = "odm/project_new"
	tplProjectDetail templates.TplName = "odm/project_detail"
)

// requireProjectMembership denies direct URLs, downloads and writes before data access.
func requireProjectMembership(ctx *context.Context, projectID int64) bool {
	allowed, err := odm_service.CanReadProject(ctx, ctx.Doer, projectID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	if !allowed {
		ctx.NotFound()
		return false
	}
	return true
}

func projectRedirect(ctx *context.Context, projectID int64, tab string) {
	target := fmt.Sprintf("%s/odm/projects/%d", setting.AppSubURL, projectID)
	if tab = strings.TrimSpace(tab); tab != "" {
		target += "?tab=" + url.QueryEscape(tab)
	}
	ctx.Redirect(target)
}

func projectLogStorageDir() string {
	return filepath.Join(setting.AppDataPath, "odm-project-logs")
}

// ProjectList renders the sales project list.
func ProjectList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	keyword := ctx.FormTrim("q")
	status := ctx.FormTrim("status")
	stage := ctx.FormTrim("stage")
	pageSize := setting.UI.ExplorePagingNum

	items, total, err := odm_service.ListVisibleProjectSummaries(ctx, ctx.Doer, keyword, status, stage, page, pageSize)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "机会点列表"
	ctx.Data["PageIsODMProjects"] = true
	ctx.Data["Keyword"] = keyword
	ctx.Data["Status"] = status
	ctx.Data["Stage"] = stage
	ctx.Data["Projects"] = items
	ctx.Data["Total"] = total
	ctx.Data["Link"] = setting.AppSubURL + "/odm/projects"
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()
	ctx.HTML(http.StatusOK, tplProjectList)
}

// ProjectNew renders the create-project form.
func ProjectNew(ctx *context.Context) {
	renderProjectFields(ctx, nil, odm_service.CreateProjectInput{OwnerName: ctx.Doer.Name, ProjectStatus: odm_model.ProjectStatusInProgress})
}

// ProjectCreate creates a sales project.
func ProjectCreate(ctx *context.Context) {
	input := readProjectFields(ctx)
	project, err := odm_service.CreateProject(ctx, input)
	if err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		renderProjectFields(ctx, nil, input)
		return
	}
	if syncErr := odm_service.SyncOpportunityCategoryLeads(ctx, ctx.Doer, project, input.ProductCategories); syncErr != nil {
		ctx.Flash.Warning("机会点已创建，但部分品类线索未创建：" + syncErr.Error())
		projectRedirect(ctx, project.ID, "")
		return
	}
	reportApprovalStatus(ctx, "机会点已创建", project.IsApproved)
	projectRedirect(ctx, project.ID, "")
}

// ProjectDetail renders the project workbench.
func ProjectDetail(ctx *context.Context) {
	projectID := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	tab := odm_service.NormalizeProjectDetailTab(ctx.FormTrim("tab"))
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	pageSize := setting.UI.ExplorePagingNum
	detail, err := odm_service.GetProjectDetail(ctx, ctx.Doer, projectID, odm_service.ProjectDetailQuery{Tab: tab, Page: page, PageSize: pageSize})
	if err != nil {
		ctx.NotFound()
		return
	}

	available := make([]*odm_model.Product, 0)
	if tab == odm_service.ProjectDetailTabProducts {
		readable, _, err := odm_service.ListProducts(ctx, ctx.Doer, "", 1, 200, "alphabetically")
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		linkedIDs, err := odm_model.ListProjectProductIDs(ctx, projectID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		linked := make(map[int64]bool, len(linkedIDs))
		for _, productID := range linkedIDs {
			linked[productID] = true
		}
		for _, product := range readable {
			if !linked[product.ID] {
				available = append(available, product)
			}
		}
	}

	if detail.Project.ProjectTypeID > 0 {
		if typ, err := odm_model.GetProjectTypeByID(ctx, detail.Project.ProjectTypeID); err == nil {
			ctx.Data["ProjectTypeName"] = typ.Name
		}
	}

	activeTotal := detail.LeadTotal
	switch tab {
	case odm_service.ProjectDetailTabRequirements:
		activeTotal = detail.RequirementTotal
	case odm_service.ProjectDetailTabTasks:
		activeTotal = detail.TaskTotal
	case odm_service.ProjectDetailTabProducts:
		activeTotal = detail.ProductTotal
	case odm_service.ProjectDetailTabOrders:
		activeTotal = detail.OrderTotal
	case odm_service.ProjectDetailTabAttachments:
		activeTotal = detail.AttachmentTotal
	case odm_service.ProjectDetailTabLogs:
		activeTotal = detail.LogTotal
	}

	ctx.Data["Title"] = detail.Project.ProjectName
	ctx.Data["PageIsODMProjects"] = true
	ctx.Data["Project"] = detail.Project
	ctx.Data["ActiveTab"] = tab
	ctx.Data["Orders"] = detail.Orders
	ctx.Data["OrderForm"] = newOrderForm()
	ctx.Data["Products"] = detail.Products
	ctx.Data["ProjectTasks"] = detail.Tasks
	ctx.Data["ProjectTaskTotal"] = detail.TaskTotal
	ctx.Data["Leads"] = detail.Leads
	ctx.Data["LeadTotal"] = detail.LeadTotal
	ctx.Data["RequirementTotal"] = detail.RequirementTotal
	ctx.Data["ProductTotal"] = detail.ProductTotal
	ctx.Data["OrderTotal"] = detail.OrderTotal
	ctx.Data["AttachmentTotal"] = detail.AttachmentTotal
	ctx.Data["LogTotal"] = detail.LogTotal
	ctx.Data["Logs"] = detail.Logs
	ctx.Data["Milestones"] = detail.Milestones
	ctx.Data["LifecycleLogs"] = detail.LifecycleLogs
	ctx.Data["Requirements"] = detail.Requirements
	ctx.Data["ProjectAttachments"] = detail.Attachments
	ctx.Data["StageTrack"] = detail.StageTrack
	ctx.Data["Advance"] = detail.Advance
	ctx.Data["AvailableProducts"] = available
	ctx.Data["AttachmentEnabled"] = setting.Attachment.Enabled
	ctx.Data["StageLabels"] = odm_service.ProjectStageLabelMap(ctx)
	ctx.Data["StateLabels"] = map[string]string{"active": "正常推进", "paused": "已暂停", "terminated": "已终止", "lost": "未成交", "completed": "已完成"}
	ctx.Data["Link"] = fmt.Sprintf("%s/odm/projects/%d", setting.AppSubURL, projectID)
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(activeTotal).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()
	ctx.HTML(http.StatusOK, tplProjectDetail)
}

// ProjectAdvance moves the project forward by one configured stage after field updates and AND checks.
func ProjectAdvance(ctx *context.Context) {
	projectID := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	values := map[string]string{}
	for _, field := range odm_service.ProjectStageFieldCatalog() {
		if field.Writable {
			values[field.Key] = ctx.FormString("field_" + field.Key)
		}
	}
	err := odm_service.AdvanceProjectStage(ctx, odm_service.AdvanceProjectInput{
		ProjectID: projectID,
		ActorID:   ctx.Doer.ID,
		Note:      ctx.FormTrim("note"),
		Values:    values,
	})
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("机会点已推进到下一阶段")
	}
	projectRedirect(ctx, projectID, "")
}

// ProjectAttachmentCreate uploads project-level attachments through the permission gate.
func ProjectAttachmentCreate(ctx *context.Context) {
	projectID := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	var files []*multipart.FileHeader
	if strings.HasPrefix(ctx.Req.Header.Get("Content-Type"), "multipart/form-data") {
		if err := ctx.Req.ParseMultipartForm(8 << 20); err != nil {
			ctx.Flash.Error("无法读取上传文件，请检查请求大小限制后重新选择附件")
			projectRedirect(ctx, projectID, "attachments")
			return
		}
		if ctx.Req.MultipartForm != nil {
			files = ctx.Req.MultipartForm.File["attachments"]
		}
	}
	if err := odm_service.SaveProjectAttachments(ctx, ctx.Doer, projectID, files); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("机会点附件已上传")
	}
	projectRedirect(ctx, projectID, "attachments")
}

// ProjectOrderCreate adds an order to a project.
func ProjectOrderCreate(ctx *context.Context) {
	projectID := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	err := odm_service.CreateProjectOrder(ctx, odm_service.CreateOrderInput{
		OrderCommercialInput: orderCommercialForm(ctx),
		ProjectID:   projectID,
		OrderCode:   ctx.FormTrim("order_code"),
		OrderName:   ctx.FormTrim("order_name"),
		Quantity:    ctx.FormInt64("quantity"),
		Amount:      ctx.FormTrim("amount"),
		OrderStatus: ctx.FormTrim("order_status"),
		OrderedAt:   ctx.FormTrim("ordered_at"),
		Remark:      ctx.FormTrim("remark"),
		CreatedBy:   ctx.Doer.ID,
	})
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("订单已添加")
	}
	projectRedirect(ctx, projectID, "orders")
}

func ProjectOrderDeliveryCreate(ctx *context.Context) {
	projectID, orderID := ctx.PathParamInt64("id"), ctx.PathParamInt64("order_id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	err := odm_service.CreateProjectOrderDelivery(ctx, odm_service.CreateOrderDeliveryInput{
		ProjectID: projectID, OrderID: orderID, Quantity: ctx.FormInt64("quantity"),
		OrderLineID: ctx.FormInt64("order_line_id"), ShipmentPlanID: ctx.FormInt64("shipment_plan_id"),
		DeliveryNo: ctx.FormTrim("delivery_no"), DeliveryAt: ctx.FormTrim("delivery_at"),
		Status: ctx.FormTrim("delivery_status"), Remark: ctx.FormTrim("remark"), CreatedBy: ctx.Doer.ID,
	})
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("订单交付记录已保存")
	}
	projectOrderRedirect(ctx, projectID, orderID)
}
func ProjectOrderPaymentCreate(ctx *context.Context) {
	projectID, orderID := ctx.PathParamInt64("id"), ctx.PathParamInt64("order_id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	err := odm_service.CreateProjectOrderPayment(ctx, odm_service.CreateOrderPaymentInput{
		ProjectID: projectID, OrderID: orderID, Amount: ctx.FormTrim("amount"), PaidAt: ctx.FormTrim("paid_at"),
		Method: ctx.FormTrim("payment_method"), ReferenceNo: ctx.FormTrim("reference_no"),
		Remark: ctx.FormTrim("remark"), CreatedBy: ctx.Doer.ID,
	})
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("收款记录已保存")
	}
	projectOrderRedirect(ctx, projectID, orderID)
}

// ProjectProductAdd links a product to a project.
func ProjectProductAdd(ctx *context.Context) {
	projectID := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	productID := ctx.FormInt64("product_id")
	err := odm_service.AddProjectProduct(ctx, ctx.Doer, projectID, productID)
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("产品已关联")
	}
	projectRedirect(ctx, projectID, "products")
}

// ProjectProductRemove unlinks a product from a project.
func ProjectProductRemove(ctx *context.Context) {
	projectID := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	productID := ctx.PathParamInt64("product_id")
	err := odm_service.RemoveProjectProduct(ctx, projectID, productID)
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("已取消产品关联")
	}
	projectRedirect(ctx, projectID, "products")
}

// ProjectLogCreate adds a follow-up log, with optional attachments.
func ProjectLogCreate(ctx *context.Context) {
	projectID := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	content := ctx.FormTrim("content")

	logEntry, err := odm_service.CreateProjectLog(ctx, projectID, ctx.Doer.ID, content)
	if err != nil {
		ctx.Flash.Error(err.Error())
		projectRedirect(ctx, projectID, "logs")
		return
	}

	if err := ctx.Req.ParseMultipartForm(32 << 20); err == nil && ctx.Req.MultipartForm != nil {
		files := ctx.Req.MultipartForm.File["attachments"]
		if err := os.MkdirAll(projectLogStorageDir(), os.ModePerm); err != nil && len(files) > 0 {
			ctx.Flash.Warning("跟进日志已保存，但附件目录创建失败：" + err.Error())
			projectRedirect(ctx, projectID, "logs")
			return
		}
		for _, header := range files {
			if header == nil || header.Filename == "" {
				continue
			}
			src, err := header.Open()
			if err != nil {
				ctx.Flash.Warning("跟进日志已保存，部分附件读取失败：" + err.Error())
				break
			}
			data, readErr := io.ReadAll(io.LimitReader(src, 20<<20+1))
			_ = src.Close()
			if readErr != nil {
				ctx.Flash.Warning("跟进日志已保存，部分附件读取失败：" + readErr.Error())
				break
			}
			if len(data) > 20<<20 {
				ctx.Flash.Warning("跟进日志已保存，单个附件不能超过 20MB")
				break
			}
			storageName := uuid.New().String()
			path := filepath.Join(projectLogStorageDir(), storageName)
			if err := os.WriteFile(path, data, 0o644); err != nil {
				ctx.Flash.Warning("跟进日志已保存，部分附件写入失败：" + err.Error())
				break
			}
			fileName := filepath.Base(header.Filename)
			if err := odm_service.AddProjectLogAttachment(ctx, logEntry.ID, fileName, storageName, int64(len(data))); err != nil {
				_ = os.Remove(path)
				ctx.Flash.Warning("跟进日志已保存，部分附件记录失败：" + err.Error())
				break
			}
		}
	}

	ctx.Flash.Success("跟进日志已记录")
	projectRedirect(ctx, projectID, "logs")
}

// ProjectLogAttachment downloads a follow-up attachment.
func ProjectLogAttachment(ctx *context.Context) {
	projectID := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	logID := ctx.PathParamInt64("log_id")
	attachmentID := ctx.PathParamInt64("attachment_id")

	logEntry, err := odm_model.GetProjectLogByID(ctx, logID)
	if err != nil || logEntry.ProjectID != projectID {
		ctx.NotFound()
		return
	}
	attachment, err := odm_model.GetProjectLogAttachment(ctx, attachmentID)
	if err != nil || attachment.LogID != logID {
		ctx.NotFound()
		return
	}
	path := filepath.Join(projectLogStorageDir(), filepath.Base(attachment.StorageName))
	if _, err := os.Stat(path); err != nil {
		ctx.NotFound()
		return
	}
	ctx.RespHeader().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", attachment.FileName))
	http.ServeFile(ctx.Resp, ctx.Req, path)
}

// ProjectMilestoneCreate adds a milestone.
func ProjectMilestoneCreate(ctx *context.Context) {
	projectID := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	err := odm_service.CreateProjectMilestone(
		ctx,
		projectID,
		ctx.Doer.ID,
		ctx.FormTrim("title"),
		ctx.FormTrim("due_at"),
	)
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("里程碑已添加")
	}
	projectRedirect(ctx, projectID, "")
}

// ProjectMilestoneComplete marks a milestone as completed.
func ProjectMilestoneComplete(ctx *context.Context) {
	projectID := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	milestoneID := ctx.PathParamInt64("milestone_id")
	err := odm_service.CompleteProjectMilestone(ctx, projectID, milestoneID)
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("里程碑已完成")
	}
	projectRedirect(ctx, projectID, "")
}

