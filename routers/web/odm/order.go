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
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	keyword := ctx.FormTrim("q")
	status := ctx.FormTrim("status")
	const pageSize = 20

	items, total, err := odm_service.ListVisibleOrderItems(ctx, ctx.Doer, keyword, status, page, pageSize)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "订单管理"
	ctx.Data["PageIsODMOrders"] = true
	ctx.Data["Orders"] = items
	ctx.Data["Total"] = total
	ctx.Data["Keyword"] = keyword
	ctx.Data["Status"] = status
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).TotalCount(total).PerPageLimit(pageSize).CurPage(page).Build()
	ctx.Data["ListPaginationLabel"] = "订单列表分页"
	publishListTools(ctx, "order", "/odm/orders")
	ctx.HTML(http.StatusOK, tplOrderList)
}
