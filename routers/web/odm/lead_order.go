// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func prepareLeadOrderEntry(ctx *context.Context, lead *odm_model.Lead) error {
	if lead.ProjectID <= 0 || lead.ProductID <= 0 {
		return nil
	}
	project, err := odm_model.GetProjectByID(ctx, lead.ProjectID)
	if err != nil {
		return err
	}
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if !project.IsApproved || nav == nil || !nav.HasPerm("odm:project:order-add") || odm_service.EnsureCanReadProject(ctx, ctx.Doer, project.ID) != nil {
		return nil
	}
	ctx.Data["CanEnterLeadOrder"] = true
	sources, err := odm_service.ListLeadOrderPriceSources(ctx, ctx.Doer, lead.ID)
	if err != nil {
		return err
	}
	ctx.Data["LeadOrderSources"] = sources
	if ctx.Data["OrderForm"] == nil {
		ctx.Data["OrderForm"] = newOrderForm()
		ctx.Data["OrderEntryLines"] = []odm_service.OrderLineInput{{ItemType: "goods", Quantity: 1}}
	}
	return nil
}

func readLeadOrderLines(ctx *context.Context) ([]odm_service.OrderLineInput, error) {
	if err := ctx.Req.ParseForm(); err != nil {
		return nil, fmt.Errorf("读取订单明细失败")
	}
	values := ctx.Req.PostForm
	source, typ, qty := values["goods_source"], values["item_type"], values["quantity"]
	delivery, remark := values["expected_delivery"], values["line_remark"]
	size := len(source)
	if size == 0 || size > 500 || len(typ) != size || len(qty) != size || len(delivery) != size || len(remark) != size {
		return nil, fmt.Errorf("请完整填写1至500条订单明细")
	}
	lines := make([]odm_service.OrderLineInput, size)
	for i := range lines {
		// Invalid or out-of-range values are rejected by the service.
		quantity, _ := strconv.ParseInt(strings.TrimSpace(qty[i]), 10, 64)
		lines[i] = odm_service.OrderLineInput{
			GoodsSource: strings.TrimSpace(source[i]), ItemType: strings.TrimSpace(typ[i]),
			Quantity: quantity, ExpectedDelivery: strings.TrimSpace(delivery[i]), Remark: strings.TrimSpace(remark[i]),
		}
	}
	return lines, nil
}

func LeadOrderCreate(ctx *context.Context) {
	leadID := ctx.PathParamInt64("id")
	lead, err := odm_service.GetReadableLead(ctx, ctx.Doer, leadID)
	if err != nil {
		ctx.NotFound()
		return
	}
	if lead.ProjectID > 0 && !requireProjectMembership(ctx, lead.ProjectID) {
		return
	}
	header := odm_service.OrderHeaderInput{
		OrderCommercialInput: orderCommercialForm(ctx),
		OrderName: ctx.FormTrim("order_name"), OrderedAt: ctx.FormTrim("ordered_at"),
		OrderStatus: ctx.FormTrim("order_status"), Remark: ctx.FormTrim("remark"),
	}
	code := ctx.FormTrim("order_code")
	lines, err := readLeadOrderLines(ctx)
	if err == nil {
		err = odm_service.CreateLeadOrder(ctx, ctx.Doer, leadID, code, header, lines)
	}
	if err == nil {
		ctx.Flash.Success("订单已录入")
		ctx.Redirect(leadPath(leadID) + "?tab=orders")
		return
	}

	form := newOrderForm()
	form.OrderCode, form.OrderName, form.OrderStatus, form.Remark = code, header.OrderName, header.OrderStatus, header.Remark
	form.OrderedAt, _ = time.Parse(time.DateOnly, header.OrderedAt)
	form.CustomerPO, form.ContactName, form.ContactPhone = header.CustomerPO, header.ContactName, header.ContactPhone
	form.ShippingAddress, form.PaymentTerms, form.ShippingMethod = header.ShippingAddress, header.PaymentTerms, header.ShippingMethod
	form.InvoiceType, form.Currency = header.InvoiceType, header.Currency
	form.ExchangeRateText, form.DepositRateText, form.PriceListName = header.ExchangeRate, header.DepositRate, header.PriceListName
	form.FSCNote, form.ImportantNote = header.FSCNote, header.ImportantNote
	if len(lines) == 0 {
		lines = []odm_service.OrderLineInput{{ItemType: "goods", Quantity: 1}}
	}
	ctx.Data["OrderForm"], ctx.Data["OrderEntryLines"] = form, lines
	ctx.Data["LeadOrderError"] = err.Error()
	renderLeadDetail(ctx, http.StatusUnprocessableEntity, leadTabOrders)
}
