// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"

	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const tplOrderList templates.TplName = "odm/order_list"

// OrderList shows orders the account may see through opportunity data scope.
func OrderList(ctx *context.Context) {
	page := listPageNum(ctx, "page")
	pageSize := resolveListPageSize(ctx, "order")
	keyword := ctx.FormTrim("q")
	grid := orderGrid(ctx)

	items, total, err := odm_service.ListVisibleOrderItems(ctx, ctx.Doer, keyword, "", grid.Spec(), page, pageSize)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "订单管理"
	ctx.Data["PageIsODMOrders"] = true
	ctx.Data["Orders"] = items
	ctx.Data["Total"] = total
	ctx.Data["Keyword"] = keyword
	publishListPager(ctx, "order", total, page, pageSize)
	batch := publishListTools(ctx, "order", "/odm/orders")
	publishListToolbar(ctx, orderToolbar, grid, batch)
	rememberListQuery(ctx, "/odm/orders", listReturnCookieOrders)
	ctx.HTML(http.StatusOK, tplOrderList)
}
