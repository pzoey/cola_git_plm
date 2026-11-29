// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/url"
	"strconv"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// Inquiry return kinds. Only these enums are accepted from the request; the
// return URL is always built on the server from fixed paths and integers.
const (
	inquiryReturnTask     = "task"
	inquiryReturnProduct  = "product"
	inquiryReturnMaterial = "material"
)

// inquiryReturnQuery is the source context an inquiry page was opened from.
type inquiryReturnQuery struct {
	From      string
	TaskID    int64
	ProductID int64
	VersionID int64
	Tab       string
}

func normalizeInquiryReturnTab(tab string) string {
	switch tab {
	case "files", "info", "bom", "cost", "tasks", "releases", "members":
		return tab
	default:
		return ""
	}
}

// parseInquiryReturn reads the source context from the query or POST form.
func parseInquiryReturn(ctx *context.Context) inquiryReturnQuery {
	q := inquiryReturnQuery{From: inquiryReturnMaterial}
	switch ctx.FormTrim("from") {
	case inquiryReturnTask:
		if taskID := ctx.FormInt64("task_id"); taskID > 0 {
			q.From, q.TaskID = inquiryReturnTask, taskID
		}
	case inquiryReturnProduct:
		productID, versionID := ctx.FormInt64("product_id"), ctx.FormInt64("version_id")
		if productID > 0 && versionID > 0 {
			q.From, q.ProductID, q.VersionID = inquiryReturnProduct, productID, versionID
			q.Tab = normalizeInquiryReturnTab(ctx.FormTrim("tab"))
			if q.Tab == "" {
				q.Tab = "bom"
			}
		}
	}
	return q
}

// inquiryDetailURL builds the inquiry detail URL that keeps the source context.
func inquiryDetailURL(id int64, q inquiryReturnQuery) string {
	base := fmt.Sprintf("%s/odm/inquiries/%d", setting.AppSubURL, id)
	values := url.Values{}
	switch {
	case q.From == inquiryReturnTask && q.TaskID > 0:
		values.Set("from", inquiryReturnTask)
		values.Set("task_id", strconv.FormatInt(q.TaskID, 10))
	case q.From == inquiryReturnProduct && q.ProductID > 0 && q.VersionID > 0:
		tab := normalizeInquiryReturnTab(q.Tab)
		if tab == "" {
			tab = "bom"
		}
		values.Set("from", inquiryReturnProduct)
		values.Set("product_id", strconv.FormatInt(q.ProductID, 10))
		values.Set("version_id", strconv.FormatInt(q.VersionID, 10))
		values.Set("tab", tab)
	default:
		return base
	}
	return base + "?" + values.Encode()
}

// inquiryTaskStatusLabel uses the same wording as the task pages.
func inquiryTaskStatusLabel(status string) string {
	switch status {
	case odm_model.ProjectTaskStatusPlanned:
		return "计划中"
	case odm_model.ProjectTaskStatusPending:
		return "待处理"
	case odm_model.ProjectTaskStatusInProgress:
		return "处理中"
	case odm_model.ProjectTaskStatusCompleted:
		return "已完成"
	case odm_model.ProjectTaskStatusRejected:
		return "已驳回"
	case odm_model.ProjectTaskStatusCancelled:
		return "已取消"
	default:
		return status
	}
}

// resolveInquiryReturn verifies the requested source and sets the return
// entry of the inquiry detail page. Any unverifiable source silently falls
// back to the inquiry's material; only lookup errors are returned.
func resolveInquiryReturn(ctx *context.Context, inquiry *odm_model.MaterialInquiry) error {
	q := parseInquiryReturn(ctx)
	ctx.Data["InquiryReturnKind"] = inquiryReturnMaterial
	ctx.Data["InquiryReturnURL"] = materialURL(inquiry.MaterialID)
	ctx.Data["InquiryReturnLabel"] = "返回物料"
	ctx.Data["InquiryReturnFrom"] = ""
	ctx.Data["InquiryReturnTaskID"] = int64(0)
	ctx.Data["InquiryReturnProductID"] = int64(0)
	ctx.Data["InquiryReturnVersionID"] = int64(0)
	ctx.Data["InquiryReturnTab"] = ""

	switch q.From {
	case inquiryReturnTask:
		task := new(odm_model.ProjectTask)
		has, err := db.GetEngine(ctx).ID(q.TaskID).Get(task)
		if err != nil {
			return err
		}
		if !has || task.MaterialInquiryID != inquiry.ID {
			return nil
		}
		ok, err := odm_service.CanReadProjectTask(ctx, ctx.Doer, task)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		ctx.Data["InquiryReturnKind"] = inquiryReturnTask
		ctx.Data["InquiryReturnURL"] = taskDetailPath(task.ID)
		ctx.Data["InquiryReturnLabel"] = "返回原任务"
		ctx.Data["InquiryReturnFrom"] = inquiryReturnTask
		ctx.Data["InquiryReturnTaskID"] = task.ID
		ctx.Data["InquiryReturnTaskCode"] = task.TaskCode
		ctx.Data["InquiryReturnTaskTitle"] = task.TaskTitle
		ctx.Data["InquiryReturnTaskStatusLabel"] = inquiryTaskStatusLabel(task.TaskStatus)
	case inquiryReturnProduct:
		version := new(odm_model.ProductVersion)
		has, err := db.GetEngine(ctx).ID(q.VersionID).Get(version)
		if err != nil {
			return err
		}
		if !has || version.ProductID != q.ProductID {
			return nil
		}
		ok, err := odm_service.CanReadProductVersionData(ctx, ctx.Doer, version.ID)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		ctx.Data["InquiryReturnKind"] = inquiryReturnProduct
		ctx.Data["InquiryReturnURL"] = fmt.Sprintf("%s/odm/products/%d?tab=%s&version_id=%d", setting.AppSubURL, q.ProductID, q.Tab, version.ID)
		ctx.Data["InquiryReturnLabel"] = "返回产品配置版本"
		ctx.Data["InquiryReturnFrom"] = inquiryReturnProduct
		ctx.Data["InquiryReturnProductID"] = q.ProductID
		ctx.Data["InquiryReturnVersionID"] = version.ID
		ctx.Data["InquiryReturnTab"] = q.Tab
	}
	return nil
}
