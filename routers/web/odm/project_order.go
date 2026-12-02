// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"
	"time"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func orderCommercialForm(ctx *context.Context) odm_service.OrderCommercialInput {
	return odm_service.OrderCommercialInput{
		CustomerPO: ctx.FormTrim("customer_po"), ContactName: ctx.FormTrim("contact_name"), ContactPhone: ctx.FormTrim("contact_phone"), ShippingAddress: ctx.FormTrim("shipping_address"),
		PaymentTerms: ctx.FormTrim("payment_terms"), ShippingMethod: ctx.FormTrim("shipping_method"), InvoiceType: ctx.FormTrim("invoice_type"), Currency: ctx.FormTrim("currency"), ExchangeRate: ctx.FormTrim("exchange_rate"),
		DepositRate: ctx.FormTrim("deposit_rate"), PriceListName: ctx.FormTrim("price_list_name"), FSCNote: ctx.FormTrim("fsc_note"), ImportantNote: ctx.FormTrim("important_note"),
	}
}

func newOrderForm() *odm_service.ProjectOrderDetailView {
	return &odm_service.ProjectOrderDetailView{ProjectOrder: &odm_model.ProjectOrder{Currency:"CNY", ExchangeRateMicros:1000000, OrderStatus:"draft", OrderedAt:time.Now()}, ExchangeRateText:"1.000000", DepositRateText:"0.00"}
}

func projectOrderRedirect(ctx *context.Context, projectID, orderID int64, fragment string) {
	target := fmt.Sprintf("%s/odm/projects/%d/orders/%d", setting.AppSubURL, projectID, orderID)
	switch fragment {
	case "order-commercial", "order-lines", "order-shipment-plans", "order-fulfillment":
		target += "#" + fragment
	}
	ctx.Redirect(target)
}

func projectOrderResult(ctx *context.Context, projectID, orderID int64, fragment string, err error) {
	if err != nil { ctx.Flash.Error(err.Error()) } else { ctx.Flash.Success("订单已更新") }
	projectOrderRedirect(ctx, projectID, orderID, fragment)
}

func ProjectOrderDetail(ctx *context.Context) {
	projectID, orderID := ctx.PathParamInt64("id"), ctx.PathParamInt64("order_id")
	if !requireProjectMembership(ctx, projectID) { return }
	order, err := odm_model.GetProjectOrderByID(ctx, orderID)
	if err != nil || order.ProjectID != projectID { ctx.NotFound(); return }
	detail, err := odm_service.GetProjectOrderDetail(ctx, ctx.Doer, projectID, orderID)
	if err != nil { ctx.ServerErrorAuto(err); return }
	ctx.Data["Title"] = detail.OrderName
	ctx.Data["Order"], ctx.Data["OrderForm"] = detail, detail
	// Four grids share one personal page size; each keeps its own page parameter.
	ctx.Data["LineRows"], ctx.Data["LinePager"] = paginateList(ctx, "order_detail", "line_page", detail.Lines)
	ctx.Data["PlanRows"], ctx.Data["PlanPager"] = paginateList(ctx, "order_detail", "plan_page", detail.Plans)
	ctx.Data["DeliveryRows"], ctx.Data["DeliveryPager"] = paginateList(ctx, "order_detail", "delivery_page", detail.Deliveries)
	ctx.Data["PaymentRows"], ctx.Data["PaymentPager"] = paginateList(ctx, "order_detail", "payment_page", detail.Payments)
	ctx.HTML(http.StatusOK, "odm/project_order_detail")
}

func validOrderRevision(ctx *context.Context, fragment string) bool {
	if ctx.FormTrim("revision") == "" || ctx.FormInt64("revision") < 0 {
		ctx.Flash.Error("页面版本无效，请刷新后重试")
		projectOrderRedirect(ctx, ctx.PathParamInt64("id"), ctx.PathParamInt64("order_id"), fragment)
		return false
	}
	return true
}

func ProjectOrderUpdate(ctx *context.Context) {
	projectID, orderID := ctx.PathParamInt64("id"), ctx.PathParamInt64("order_id")
	if !requireProjectMembership(ctx, projectID) || !validOrderRevision(ctx, "order-commercial") { return }
	err := odm_service.UpdateProjectOrder(ctx, projectID, orderID, ctx.Doer.ID, ctx.FormInt64("revision"), odm_service.OrderHeaderInput{
		OrderCommercialInput:orderCommercialForm(ctx), OrderName:ctx.FormTrim("order_name"), OrderStatus:ctx.FormTrim("order_status"), OrderedAt:ctx.FormTrim("ordered_at"), Remark:ctx.FormTrim("remark"),
	})
	projectOrderResult(ctx, projectID, orderID, "order-commercial", err)
}

func ProjectOrderLineSave(ctx *context.Context) {
	projectID, orderID := ctx.PathParamInt64("id"), ctx.PathParamInt64("order_id")
	if !requireProjectMembership(ctx, projectID) || !validOrderRevision(ctx, "order-lines") { return }
	err := odm_service.SaveProjectOrderLine(ctx, projectID, orderID, ctx.PathParamInt64("line_id"), ctx.Doer.ID, ctx.FormInt64("revision"), odm_service.OrderLineInput{
		CustomerPO:ctx.FormTrim("customer_po"), ItemType:ctx.FormTrim("item_type"), ProductCode:ctx.FormTrim("product_code"), ProductName:ctx.FormTrim("product_name"), Specification:ctx.FormTrim("specification"), Unit:"件", Quantity:ctx.FormInt64("quantity"), UnitPrice:ctx.FormTrim("unit_price"), OriginalPrice:ctx.FormTrim("original_price"), Remark:ctx.FormTrim("remark"), GoodsSource:ctx.FormTrim("goods_source"), ReplaceLegacy:ctx.FormBool("replace_legacy"),
	}, ctx.FormTrim("action") == "delete")
	projectOrderResult(ctx, projectID, orderID, "order-lines", err)
}

func ProjectOrderShipmentPlanSave(ctx *context.Context) {
	projectID, orderID := ctx.PathParamInt64("id"), ctx.PathParamInt64("order_id")
	if !requireProjectMembership(ctx, projectID) || !validOrderRevision(ctx, "order-shipment-plans") { return }
	err := odm_service.SaveProjectOrderShipmentPlan(ctx, projectID, orderID, ctx.PathParamInt64("plan_id"), ctx.Doer.ID, ctx.FormInt64("revision"), odm_service.OrderShipmentPlanInput{
		OrderLineID:ctx.FormInt64("order_line_id"), Quantity:ctx.FormInt64("quantity"), PlannedShipAt:ctx.FormTrim("planned_ship_at"), PlannedArrivalAt:ctx.FormTrim("planned_arrival_at"), ShippingMethod:ctx.FormTrim("shipping_method"), SupplyType:ctx.FormTrim("supply_type"), Warehouse:ctx.FormTrim("warehouse"), ShippingAddress:ctx.FormTrim("shipping_address"), Remark:ctx.FormTrim("remark"),
	}, ctx.FormTrim("action") == "delete")
	projectOrderResult(ctx, projectID, orderID, "order-shipment-plans", err)
}
