// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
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

func projectRedirect(ctx *context.Context, projectID int64) {
	ctx.Redirect(fmt.Sprintf("%s/odm/projects/%d", setting.AppSubURL, projectID))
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

	ctx.Data["Title"] = "项目列表"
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
	ctx.Flash.Success("项目已创建")
	projectRedirect(ctx, project.ID)
}

// ProjectDetail renders the project workbench.
func ProjectDetail(ctx *context.Context) {
	projectID := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	detail, err := odm_service.GetProjectDetail(ctx, ctx.Doer, projectID)
	if err != nil {
		ctx.NotFound()
		return
	}

	// Products the current user can link to this project.
	readable, _, err := odm_service.ListProducts(ctx, ctx.Doer, "", 1, 200, "alphabetically")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	linked := make(map[int64]bool)
	for _, item := range detail.Products {
		linked[item.ProductID] = true
	}
	available := make([]*odm_model.Product, 0)
	for _, product := range readable {
		if !linked[product.ID] {
			available = append(available, product)
		}
	}

	if detail.Project.ProjectTypeID > 0 {
		if typ, err := odm_model.GetProjectTypeByID(ctx, detail.Project.ProjectTypeID); err == nil {
			ctx.Data["ProjectTypeName"] = typ.Name
		}
	}
	ctx.Data["Title"] = detail.Project.ProjectName
	ctx.Data["Project"] = detail.Project
	ctx.Data["Orders"] = detail.Orders
	ctx.Data["Products"] = detail.Products
	ctx.Data["ProjectTasks"] = detail.Tasks
	ctx.Data["ProjectTaskTotal"] = detail.TaskTotal
	ctx.Data["HasMoreProjectTasks"] = int64(len(detail.Tasks)) < detail.TaskTotal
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
		ctx.Flash.Success("项目已推进到下一阶段")
	}
	projectRedirect(ctx, projectID)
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
			projectRedirect(ctx, projectID)
			return
		}
		if ctx.Req.MultipartForm != nil {
			files = ctx.Req.MultipartForm.File["attachments"]
		}
	}
	if err := odm_service.SaveProjectAttachments(ctx, ctx.Doer, projectID, files); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("项目附件已上传")
	}
	projectRedirect(ctx, projectID)
}

// ProjectOrderCreate adds an order to a project.
func ProjectOrderCreate(ctx *context.Context) {
	projectID := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	err := odm_service.CreateProjectOrder(ctx, odm_service.CreateOrderInput{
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
	projectRedirect(ctx, projectID)
}

func ProjectOrderDeliveryCreate(ctx *context.Context) {
	projectID, orderID := ctx.PathParamInt64("id"), ctx.PathParamInt64("order_id")
	if !requireProjectMembership(ctx, projectID) {
		return
	}
	err := odm_service.CreateProjectOrderDelivery(ctx, odm_service.CreateOrderDeliveryInput{
		ProjectID: projectID, OrderID: orderID, Quantity: ctx.FormInt64("quantity"),
		DeliveryNo: ctx.FormTrim("delivery_no"), DeliveryAt: ctx.FormTrim("delivery_at"),
		Status: ctx.FormTrim("delivery_status"), Remark: ctx.FormTrim("remark"), CreatedBy: ctx.Doer.ID,
	})
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("订单交付记录已保存")
	}
	projectRedirect(ctx, projectID)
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
	projectRedirect(ctx, projectID)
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
	projectRedirect(ctx, projectID)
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
	projectRedirect(ctx, projectID)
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
		projectRedirect(ctx, projectID)
		return
	}

	if err := ctx.Req.ParseMultipartForm(32 << 20); err == nil && ctx.Req.MultipartForm != nil {
		files := ctx.Req.MultipartForm.File["attachments"]
		if err := os.MkdirAll(projectLogStorageDir(), os.ModePerm); err != nil && len(files) > 0 {
			ctx.Flash.Warning("跟进日志已保存，但附件目录创建失败：" + err.Error())
			projectRedirect(ctx, projectID)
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
	projectRedirect(ctx, projectID)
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
	projectRedirect(ctx, projectID)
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
	projectRedirect(ctx, projectID)
}
