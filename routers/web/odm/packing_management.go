// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const packingPath = "/odm/packing"

type packingGridRow struct {
	odm_service.PackingRow
	Cells []string
}

func packingTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(setting.DefaultUILocation).Format("2006-01-02 15:04:05")
}

var packingColumns = []*odm_service.ListColumn{
	{Label: "编码", Text: func(v any) string { return v.(odm_service.PackingRow).Code }},
	{Label: "类型", Text: func(v any) string { return v.(odm_service.PackingRow).KindLabel() }},
	{Label: "卡板码", Text: func(v any) string { return v.(odm_service.PackingRow).PalletCode }},
	{Label: "外箱码", Text: func(v any) string { return v.(odm_service.PackingRow).OuterCode }},
	{Label: "内箱码", Text: func(v any) string { return v.(odm_service.PackingRow).InnerCode }},
	{Label: "产品码", Text: func(v any) string { return v.(odm_service.PackingRow).ProductCode }},
	{Label: "订单号", Text: func(v any) string { return v.(odm_service.PackingRow).OrderNumber }},
	{Label: "产品名", Text: func(v any) string { return v.(odm_service.PackingRow).ProductName }},
	{Label: "装箱批次", Text: func(v any) string { return v.(odm_service.PackingRow).Batch }},
	{Label: "有效期起", Text: func(v any) string { return v.(odm_service.PackingRow).ValidFrom }},
	{Label: "有效期止", Text: func(v any) string { return v.(odm_service.PackingRow).ValidTo }},
	{Label: "已装 / 应装", Text: func(v any) string {
		row := v.(odm_service.PackingRow)
		if row.Kind == odm_service.PackingProduct {
			return ""
		}
		return fmt.Sprintf("%d / %d", row.Loaded, row.Capacity)
	}},
	{Label: "状态", Text: func(v any) string { return v.(odm_service.PackingRow).Status() }},
	{Label: "登记时间", Text: func(v any) string { return packingTime(v.(odm_service.PackingRow).CreatedAt) }},
	{Label: "装入时间", Text: func(v any) string { return packingTime(v.(odm_service.PackingRow).PackedAt) }},
	{Label: "退货时间", Text: func(v any) string { return packingTime(v.(odm_service.PackingRow).ReturnedAt) }},
}

func PackingManagement(ctx *context.Context) {
	page, size := listPageNum(ctx, "page"), resolveListPageSize(ctx, "packing")
	orderNumber, keyword := ctx.FormTrim("order"), ctx.FormTrim("q")
	items, total, err := odm_service.ListPackingRows(ctx, orderNumber, keyword, page, size)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	tasks, err := odm_service.PackingTasks(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	orderNumbers, err := odm_service.PackingOrderNumbers(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	path := setting.AppSubURL + packingPath
	query := ctx.Req.URL.Query()
	grid := odm_service.BuildListGrid(ctx, odm_service.ListGridOptions{Code: "packing", Action: path, Query: query})
	orderOptions := make([]odm_service.SchemaOption, 0, len(orderNumbers))
	for _, number := range orderNumbers {
		orderOptions = append(orderOptions, odm_service.SchemaOption{Value: number, Label: number})
	}
	// All operations on this standalone page use the packing menu grant.
	ctx.Data["ListGrid"] = grid
	ctx.Data["ListToolbar"] = &listToolbar{
		Placeholder: "搜索卡板、外箱、内箱或产品码",
		SearchSelect: &listToolbarSelect{
			Name: "order", Label: "筛选订单", AllLabel: "全部订单", Value: orderNumber, Options: orderOptions,
		},
		ModalActions: []listToolbarModal{
			{Target: "#odm-packing-new", Label: "新建容器", Icon: "octicon-plus"},
			{Target: "#odm-packing-tasks", Label: "装箱任务表", Icon: "octicon-list-unordered"},
		},
	}
	exportQuery := url.Values{}
	if orderNumber != "" {
		exportQuery.Set("order", orderNumber)
	}
	if keyword != "" {
		exportQuery.Set("q", keyword)
	}
	ctx.Data["ListBatch"] = &listBatch{ExportAllURL: path + "/export?" + exportQuery.Encode(), ExportMax: listExportMax}
	ctx.Data["Title"] = "装箱管理"
	ctx.Data["PackingPath"] = path
	ctx.Data["PackingHasFilter"] = orderNumber != "" || keyword != ""
	ctx.Data["PackingTasks"] = tasks
	ctx.Data["PackingCapacityMax"] = odm_service.PackingCapacityMax
	ctx.Data["PackingColumns"] = packingColumns

	rows := make([]packingGridRow, 0, len(items))
	for _, item := range items {
		row := packingGridRow{PackingRow: item, Cells: make([]string, 0, len(packingColumns))}
		for _, column := range packingColumns {
			row.Cells = append(row.Cells, column.Text(item))
		}
		rows = append(rows, row)
	}
	ctx.Data["PackingRows"] = rows
	publishListPager(ctx, "packing", total, page, size)
	ctx.HTML(http.StatusOK, "odm/packing_management")
}

func PackingExport(ctx *context.Context) {
	items, total, err := odm_service.ListPackingRows(ctx, ctx.FormTrim("order"), ctx.FormTrim("q"), 1, listExportMax)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if total > listExportMax {
		ctx.Flash.Error(fmt.Sprintf("筛选结果超过 %d 条，请缩小筛选范围后再导出。", listExportMax))
		query := ctx.Req.URL.Query()
		ctx.Redirect(setting.AppSubURL + packingPath + "?" + query.Encode())
		return
	}
	rows := make([]any, 0, len(items))
	for _, row := range items {
		rows = append(rows, row)
	}
	data, err := odm_service.BuildListWorkbook("装箱记录", packingColumns, rows)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	serveWorkbook(ctx, "装箱记录-"+time.Now().Format("20060102-150405")+".xlsx", data)
}

func PackingManagementWrite(ctx *context.Context) {
	id := ctx.FormInt64("unit_id")
	taskID := ctx.FormInt64("task_id")
	code := ctx.FormString("code")
	var err error
	switch ctx.FormString("action") {
	case "save_task":
		err = odm_service.SavePackingTask(ctx, &odm_model.PackingTask{
			ID: taskID, OrderNumber: ctx.FormString("order_number"), ProductName: ctx.FormString("product_name"),
			Batch: ctx.FormString("batch"), Quantity: ctx.FormInt64("quantity"), ValidFrom: ctx.FormString("valid_from"),
			ValidTo: ctx.FormString("valid_to"), InnerCapacity: ctx.FormInt("inner_capacity"),
			OuterCapacity: ctx.FormInt("outer_capacity"), PalletCapacity: ctx.FormInt("pallet_capacity"),
		})
	case "delete_task":
		err = odm_service.DeletePackingTask(ctx, taskID)
	case "create":
		_, err = odm_service.OpenPackingContainer(ctx, ctx.FormString("kind"), code, taskID)
	case "remove":
		err = odm_service.DeleteEmptyPackingContainer(ctx, id)
	case "load":
		err = odm_service.AddPackingChild(ctx, taskID, id, ctx.Doer.ID, code)
	case "return":
		if productID := ctx.FormInt64("product_id"); productID > 0 {
			var product *odm_service.PackingRow
			product, err = odm_service.PackingDetail(ctx, productID)
			if err != nil {
				break
			}
			code = product.Code
		}
		err = odm_service.ReturnPackingProduct(ctx, taskID, id, ctx.Doer.ID, code)
	default:
		ctx.HTTPError(http.StatusBadRequest)
		return
	}

	back := ctx.FormString("redirect_to")
	var problem *odm_service.PackingError
	switch {
	case errors.As(err, &problem):
		ctx.Flash.Error(problem.Message)
	case err != nil:
		ctx.ServerErrorAuto(err)
		return
	default:
		ctx.Flash.Success("已保存")
	}
	ctx.RedirectToCurrentSite(back, setting.AppSubURL+packingPath)
}
