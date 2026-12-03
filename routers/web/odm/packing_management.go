// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const packingPath = "/odm/packing"

type packingGridRow struct {
	EditURL string
	Cells   []string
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
	{Label: "保质期起始", Text: func(v any) string { return v.(odm_service.PackingRow).ValidFrom }},
	{Label: "保质期终止", Text: func(v any) string { return v.(odm_service.PackingRow).ValidTo }},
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
	orderID, keyword := ctx.FormInt64("order_id"), ctx.FormTrim("q")
	items, total, err := odm_service.ListPackingRows(ctx, orderID, keyword, page, size)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	orders, err := odm_service.PackingOrders(ctx, false)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	capacities, err := odm_service.PackingSettings(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if editID := ctx.FormInt64("edit"); editID > 0 {
		row, err := odm_service.PackingDetail(ctx, editID)
		if err != nil {
			var problem *odm_service.PackingError
			if errors.As(err, &problem) && problem.NotFound {
				ctx.NotFound()
			} else {
				ctx.ServerErrorAuto(err)
			}
			return
		}
		ctx.Data["PackingEdit"] = row
	}
	query := url.Values{}
	if orderID > 0 {
		query.Set("order_id", strconv.FormatInt(orderID, 10))
	}
	if keyword != "" {
		query.Set("q", keyword)
	}
	path := setting.AppSubURL + packingPath
	ctx.Data["PackingPath"] = path
	ctx.Data["PackingCloseURL"] = path + "?" + query.Encode()
	ctx.Data["PackingBack"] = setting.AppSubURL + ctx.Req.URL.RequestURI()
	ctx.Data["PackingExportURL"] = path + "/export?" + query.Encode()
	ctx.Data["Title"] = "装箱管理"
	ctx.Data["PackingOrders"] = orders
	ctx.Data["PackingSelectedOrder"] = orderID
	ctx.Data["PackingKeyword"] = keyword
	ctx.Data["PackingCapacities"] = capacities
	ctx.Data["PackingCapacityMax"] = odm_service.PackingCapacityMax
	ctx.Data["PackingColumns"] = packingColumns

	rows := make([]packingGridRow, 0, len(items))
	for _, item := range items {
		editQuery := ctx.Req.URL.Query()
		editQuery.Set("edit", strconv.FormatInt(item.ID, 10))
		row := packingGridRow{EditURL: path + "?" + editQuery.Encode() + "#packing-edit", Cells: make([]string, 0, len(packingColumns))}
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
	items, total, err := odm_service.ListPackingRows(ctx, ctx.FormInt64("order_id"), ctx.FormTrim("q"), 1, listExportMax)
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
	orderID := ctx.FormInt64("order_id")
	code := ctx.FormString("code")
	var err error
	switch ctx.FormString("action") {
	case "settings":
		err = odm_service.SavePackingSettings(ctx, ctx.FormInt("inner"), ctx.FormInt("outer"), ctx.FormInt("pallet"))
	case "save_order":
		err = odm_service.SavePackingOrder(ctx, &odm_model.PackingOrder{ID: orderID, Number: ctx.FormString("number"),
			ValidFrom: ctx.FormString("valid_from"), ValidTo: ctx.FormString("valid_to"), Enabled: ctx.FormString("enabled") == "1"})
	case "delete_order":
		err = odm_service.DeletePackingOrder(ctx, orderID)
	case "create":
		_, err = odm_service.OpenPackingContainer(ctx, ctx.FormString("kind"), code, orderID)
	case "resize":
		err = odm_service.ResizePackingContainer(ctx, id, ctx.FormInt("capacity"))
	case "remove":
		err = odm_service.DeleteEmptyPackingContainer(ctx, id)
	case "load":
		err = odm_service.AddPackingChild(ctx, id, ctx.Doer.ID, code)
	case "return":
		err = odm_service.ReturnPackingProduct(ctx, id, ctx.Doer.ID, code)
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
		if ctx.FormString("action") == "remove" {
			back = ""
		}
	}
	ctx.RedirectToCurrentSite(back, setting.AppSubURL+packingPath)
}
