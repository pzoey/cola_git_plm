// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const tplAdminBusinessEvents templates.TplName = "admin/odm/business_events"

const adminBusinessEventPageSize = 30

func adminBusinessEventBaseURL() string {
	return setting.AppSubURL + "/-/admin/odm/business-events"
}

// adminBusinessEventExecutorView is one registered executor on the page.
type adminBusinessEventExecutorView struct {
	Key     string
	Name    string
	Enabled bool
}

// adminBusinessEventRowView is one delivery row with its event and labels.
type adminBusinessEventRowView struct {
	Delivery       *odm_model.BusinessEventDelivery
	Event          *odm_model.BusinessEvent
	EventTypeLabel string
	StatusLabel    string
	CanRetry       bool
}

type adminBusinessEventOption struct {
	Value string
	Label string
}

// AdminBusinessEvents lists T05 event deliveries per executor with their
// result, failure reason and retry state (SDD §24.6).
func AdminBusinessEvents(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	opts := odm_model.BusinessEventDeliveryListOptions{
		Status:        ctx.FormTrim("status"),
		EventType:     ctx.FormTrim("event_type"),
		ExecutorKey:   ctx.FormTrim("executor"),
		RequirementID: ctx.FormInt64("requirement_id"),
		TaskID:        ctx.FormInt64("task_id"),
		Page:          page,
		PageSize:      adminBusinessEventPageSize,
	}
	rows, total, err := odm_model.ListBusinessEventDeliveries(ctx, opts)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	executors := make([]adminBusinessEventExecutorView, 0)
	for _, executor := range odm_service.ListBusinessEventExecutors() {
		executors = append(executors, adminBusinessEventExecutorView{
			Key: executor.Key(), Name: executor.Name(),
			Enabled: odm_service.BusinessEventExecutorEnabled(executor.Key()),
		})
	}

	ctx.Data["Title"] = "业务事件分发"
	ctx.Data["PageIsAdminODMBusinessEvents"] = true
	views := make([]adminBusinessEventRowView, 0, len(rows))
	for _, row := range rows {
		view := adminBusinessEventRowView{
			Delivery:    row.Delivery,
			Event:       row.Event,
			StatusLabel: odm_model.BusinessEventDeliveryStatusLabel(row.Delivery.Status),
			CanRetry:    row.Delivery.Status == odm_model.BusinessEventDeliveryFailed,
		}
		if row.Event != nil {
			view.EventTypeLabel = odm_model.BusinessEventTypeLabel(row.Event.EventType)
		}
		views = append(views, view)
	}
	eventTypes := make([]adminBusinessEventOption, 0, len(odm_model.BusinessEventTypes))
	for _, eventType := range odm_model.BusinessEventTypes {
		eventTypes = append(eventTypes, adminBusinessEventOption{Value: eventType, Label: odm_model.BusinessEventTypeLabel(eventType)})
	}
	statuses := make([]adminBusinessEventOption, 0, 4)
	for _, status := range []string{
		odm_model.BusinessEventDeliveryPending, odm_model.BusinessEventDeliveryProcessing,
		odm_model.BusinessEventDeliverySucceeded, odm_model.BusinessEventDeliveryFailed,
	} {
		statuses = append(statuses, adminBusinessEventOption{Value: status, Label: odm_model.BusinessEventDeliveryStatusLabel(status)})
	}

	ctx.Data["Rows"] = views
	ctx.Data["Total"] = total
	ctx.Data["Filter"] = opts
	ctx.Data["Executors"] = executors
	ctx.Data["EventTypeOptions"] = eventTypes
	ctx.Data["StatusOptions"] = statuses
	ctx.Data["CurrentURL"] = ctx.Req.URL.RequestURI()
	ctx.Data["MaxAutoAttempts"] = odm_service.BusinessEventMaxAutoAttempts()

	pageURL := func(target int) string {
		values := url.Values{}
		values.Set("page", strconv.Itoa(target))
		if opts.Status != "" {
			values.Set("status", opts.Status)
		}
		if opts.EventType != "" {
			values.Set("event_type", opts.EventType)
		}
		if opts.ExecutorKey != "" {
			values.Set("executor", opts.ExecutorKey)
		}
		if opts.RequirementID > 0 {
			values.Set("requirement_id", strconv.FormatInt(opts.RequirementID, 10))
		}
		if opts.TaskID > 0 {
			values.Set("task_id", strconv.FormatInt(opts.TaskID, 10))
		}
		return adminBusinessEventBaseURL() + "?" + values.Encode()
	}
	if page > 1 {
		ctx.Data["PrevURL"] = pageURL(page - 1)
	}
	if int64(page*adminBusinessEventPageSize) < total {
		ctx.Data["NextURL"] = pageURL(page + 1)
	}
	ctx.HTML(http.StatusOK, tplAdminBusinessEvents)
}

// AdminBusinessEventDispatch processes the due deliveries now instead of
// waiting for the cron job.
func AdminBusinessEventDispatch(ctx *context.Context) {
	processed, err := odm_service.DispatchDueBusinessEvents(ctx, 100)
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success(fmt.Sprintf("已处理 %d 条到期的执行记录", processed))
	}
	ctx.Redirect(adminBusinessEventBaseURL())
}

// AdminBusinessEventRetry retries one failed delivery at once.
func AdminBusinessEventRetry(ctx *context.Context) {
	deliveryID := ctx.PathParamInt64("id")
	if err := odm_service.RetryBusinessEventDelivery(ctx, ctx.Doer, deliveryID); err != nil {
		ctx.Flash.Error(err.Error())
	} else if delivery, err := odm_model.GetBusinessEventDeliveryByID(ctx, deliveryID); err == nil && delivery.Status == odm_model.BusinessEventDeliverySucceeded {
		ctx.Flash.Success(fmt.Sprintf("执行记录 #%d 重试成功", deliveryID))
	} else {
		ctx.Flash.Warning(fmt.Sprintf("执行记录 #%d 已重试，仍未成功，请查看失败原因", deliveryID))
	}
	ctx.RedirectToCurrentSite(ctx.FormString("redirect_to"), adminBusinessEventBaseURL())
}
