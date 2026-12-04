// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// Commercial values use fixed precision, never float64. AmountFen remains CNY
// for the existing opportunity/dashboard/receipt summaries.
type OrderCommercialInput struct {
	CustomerPO, ContactName, ContactPhone, ShippingAddress string
	PaymentTerms, ShippingMethod, InvoiceType, Currency, ExchangeRate string
	DepositRate, PriceListName, FSCNote, ImportantNote string
}

type OrderHeaderInput struct {
	OrderCommercialInput
	OrderName, OrderStatus, OrderedAt, Remark string
}

func orderDecimal(value string, places int) (int64, error) {
	value = strings.TrimSpace(value)
	if value == "" { value = "0" }
	parts := strings.Split(value, ".")
	if len(parts) > 2 || parts[0] == "" { return 0, fmt.Errorf("数值格式不正确") }
	frac := ""
	if len(parts) == 2 { frac = parts[1] }
	if len(frac) > places { return 0, fmt.Errorf("最多允许 %d 位小数", places) }
	digits := parts[0] + frac + strings.Repeat("0", places-len(frac))
	for _, c := range digits { if c < '0' || c > '9' { return 0, fmt.Errorf("请输入非负十进制数") } }
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n > 9000000000000000 { return 0, fmt.Errorf("数值过大") }
	return n, nil
}

func orderScaled(n int64, places int) string {
	scale := int64(1)
	for range places { scale *= 10 }
	return fmt.Sprintf("%d.%0*d", n/scale, places, n%scale)
}

func orderMultiply(a, b, divisor int64) (int64, error) {
	n := new(big.Int).Mul(big.NewInt(a), big.NewInt(b))
	n.Add(n, big.NewInt(divisor/2))
	n.Quo(n, big.NewInt(divisor))
	if !n.IsInt64() || n.Sign() < 0 || n.Int64() > 9000000000000000 { return 0, fmt.Errorf("订单金额超出允许范围") }
	return n.Int64(), nil
}

func orderText(value string, limit int) (string, error) {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > limit { return "", fmt.Errorf("字段内容超过 %d 字", limit) }
	return value, nil
}

func applyOrderCommercial(order *odm_model.ProjectOrder, input OrderCommercialInput) error {
	fields := []struct { dst *string; value string; limit int }{
		{&order.CustomerPO, input.CustomerPO, 100}, {&order.ContactName, input.ContactName, 100},
		{&order.ContactPhone, input.ContactPhone, 50}, {&order.ShippingAddress, input.ShippingAddress, 500},
		{&order.PaymentTerms, input.PaymentTerms, 255}, {&order.ShippingMethod, input.ShippingMethod, 100},
		{&order.InvoiceType, input.InvoiceType, 100}, {&order.PriceListName, input.PriceListName, 255},
		{&order.FSCNote, input.FSCNote, 5000}, {&order.ImportantNote, input.ImportantNote, 5000},
	}
	for _, f := range fields { v, err := orderText(f.value, f.limit); if err != nil { return err }; *f.dst = v }
	currency := strings.ToUpper(strings.TrimSpace(input.Currency))
	if currency == "" { currency = "CNY" }
	if len(currency) != 3 { return fmt.Errorf("币种应为三位代码，如 CNY、USD") }
	for _, c := range currency { if c < 'A' || c > 'Z' { return fmt.Errorf("币种代码只允许英文字母") } }
	rate := int64(1000000)
	if strings.TrimSpace(input.ExchangeRate) != "" {
		var err error
		rate, err = orderDecimal(input.ExchangeRate, 6)
		if err != nil { return fmt.Errorf("汇率：%w", err) }
	}
	if rate <= 0 || rate > 1000000000000 { return fmt.Errorf("汇率必须大于零且不超过1000000") }
	if currency == "CNY" && rate != 1000000 { return fmt.Errorf("人民币汇率必须为1") }
	deposit, err := orderDecimal(input.DepositRate, 2)
	if err != nil || deposit > 10000 { return fmt.Errorf("定金率应在0至100之间，最多两位小数") }
	order.Currency, order.ExchangeRateMicros, order.DepositRateBp = currency, rate, deposit
	return nil
}

func ensureOrderProjectWritable(ctx context.Context, projectID, actorID int64) error {
	doer, err := user_model.GetUserByID(ctx, actorID)
	if err != nil { return err }
	if err = EnsureCanReadProject(ctx, doer, projectID); err != nil { return err }
	return EnsureBusinessWritable(ctx, "project", projectID)
}

// Serialize all order mutations on the parent row, including capacity checks.
// A stale rendered form is rejected instead of overwriting another user's edit.
func mutateProjectOrder(ctx context.Context, projectID, orderID, actorID, revision int64, fn func(context.Context, *odm_model.ProjectOrder) error) error {
	if err := ensureOrderProjectWritable(ctx, projectID, actorID); err != nil { return err }
	return db.WithTx(ctx, func(tx context.Context) error {
		query := "UPDATE odm_project_order SET revision = revision + 1 WHERE id = ? AND project_id = ?"
		args := []any{query, orderID, projectID}
		if revision >= 0 { args[0] = query + " AND revision = ?"; args = append(args, revision) }
		result, err := db.GetEngine(tx).Exec(args...)
		if err != nil { return err }
		rows, err := result.RowsAffected()
		if err != nil { return err }
		if rows != 1 { return fmt.Errorf("订单已被更新或不存在，请刷新页面后重试") }
		order, err := odm_model.GetProjectOrderByID(tx, orderID)
		if err != nil { return err }
		return fn(tx, order)
	})
}

func orderHasActivity(ctx context.Context, orderID int64) (bool, error) {
	for _, bean := range []any{new(odm_model.ProjectOrderDelivery), new(odm_model.ProjectOrderPayment)} {
		found, err := db.GetEngine(ctx).Where("order_id = ?", orderID).Exist(bean)
		if err != nil || found { return found, err }
	}
	return false, nil
}

func refreshOrderTotals(ctx context.Context, order *odm_model.ProjectOrder) error {
	lines, err := odm_model.ListProjectOrderLines(ctx, order.ID)
	if err != nil { return err }
	var quantity, amount int64
	for _, line := range lines {
		if quantity > 1000000000-line.Quantity || amount > 9000000000000000-line.AmountFen { return fmt.Errorf("订单汇总数值过大") }
		quantity += line.Quantity; amount += line.AmountFen
	}
	base, err := orderMultiply(amount, order.ExchangeRateMicros, 1000000)
	if err != nil { return err }
	order.Quantity, order.CurrencyAmountFen, order.AmountFen = quantity, amount, base
	_, err = db.GetEngine(ctx).ID(order.ID).Cols("quantity", "currency_amount_fen", "amount_fen").Update(order)
	return err
}

func UpdateProjectOrder(ctx context.Context, projectID, orderID, actorID, revision int64, input OrderHeaderInput) error {
	return mutateProjectOrder(ctx, projectID, orderID, actorID, revision, func(tx context.Context, order *odm_model.ProjectOrder) error {
		previousCurrency, previousRate := order.Currency, order.ExchangeRateMicros
		if err := applyOrderCommercial(order, input.OrderCommercialInput); err != nil { return err }
		activity, err := orderHasActivity(tx, order.ID)
		if err != nil { return err }
		lines, err := odm_model.ListProjectOrderLines(tx, order.ID)
		if err != nil { return err }
		if order.LeadID > 0 && order.Currency != effectiveQuoteCurrency {
			for _, line := range lines {
				if line.ItemType == "goods" {
					return fmt.Errorf("商品行使用人民币发布价，不能更改订单币种")
				}
			}
		}
		if (activity || (len(lines) == 0 && (order.Quantity != 0 || order.AmountFen != 0))) && (previousCurrency != order.Currency || previousRate != order.ExchangeRateMicros) {
			return fmt.Errorf("已有履约记录或历史汇总的订单不能更改币种和汇率")
		}
		if !isValidOrderStatus(input.OrderStatus) { return fmt.Errorf("订单状态无效") }
		if order.OrderStatus == odm_model.ProjectOrderStatusCancelled && input.OrderStatus != order.OrderStatus { return fmt.Errorf("已取消订单不能恢复") }
		if input.OrderStatus == odm_model.ProjectOrderStatusCancelled && activity { return fmt.Errorf("已有交付或收款的订单不能直接取消") }
		if input.OrderStatus == odm_model.ProjectOrderStatusDelivered && len(lines) > 0 {
			deliveries, err := odm_model.ListOrderDeliveries(tx, []int64{order.ID})
			if err != nil { return err }
			var shipped int64
			for _, item := range deliveries[order.ID] { shipped += item.Quantity }
			if order.Quantity <= 0 || shipped < order.Quantity { return fmt.Errorf("实际发货尚未完成，不能标记已交付") }
		}
		order.OrderName, err = orderText(input.OrderName, 255)
		if err != nil { return err }
		if order.OrderName == "" { order.OrderName = order.OrderCode }
		order.Remark, err = orderText(input.Remark, 500)
		if err != nil { return err }
		at, err := ParseDate(input.OrderedAt)
		if err != nil || at.IsZero() { return fmt.Errorf("请填写有效下单日期") }
		order.OrderedAt, order.OrderStatus = at, input.OrderStatus
		_, err = db.GetEngine(tx).ID(order.ID).Cols("order_name", "order_status", "ordered_at", "remark", "customer_po", "contact_name", "contact_phone", "shipping_address", "payment_terms", "shipping_method", "invoice_type", "currency", "exchange_rate_micros", "deposit_rate_bp", "price_list_name", "fsc_note", "important_note").Update(order)
		if err != nil { return err }
		if len(lines) > 0 { return refreshOrderTotals(tx, order) }
		return nil
	})
}

type OrderLineInput struct {
	ItemType string
	Quantity int64
	Remark, ExpectedDelivery string
	// GoodsSource is "leadID:releasePriceTierID" for both goods and gifts.
	GoodsSource string
}

func SaveProjectOrderLine(ctx context.Context, projectID, orderID, lineID, actorID, revision int64, input OrderLineInput, remove bool) error {
	return mutateProjectOrder(ctx, projectID, orderID, actorID, revision, func(tx context.Context, order *odm_model.ProjectOrder) error {
		if order.OrderStatus == odm_model.ProjectOrderStatusCancelled || order.OrderStatus == odm_model.ProjectOrderStatusDelivered { return fmt.Errorf("已取消或已交付订单不能修改明细") }
		if order.LeadID <= 0 { return fmt.Errorf("没有来源线索的历史订单不能录入明细") }
		doer, err := user_model.GetUserByID(tx, actorID)
		if err != nil { return err }
		lead, err := GetReadableLead(tx, doer, order.LeadID)
		if err != nil { return err }
		if lead.ProjectID != projectID { return fmt.Errorf("订单来源线索不属于当前机会点") }
		activity, err := orderHasActivity(tx, order.ID)
		if err != nil { return err }
		if activity { return fmt.Errorf("订单已有实际交付或收款，明细已锁定") }
		lines, err := odm_model.ListProjectOrderLines(tx, order.ID)
		if err != nil { return err }
		line := new(odm_model.ProjectOrderLine)
		if lineID > 0 {
			found := false
			for _, item := range lines { if item.ID == lineID { line = item; found = true; break } }
			if !found { return fmt.Errorf("明细不属于当前订单") }
		} else {
			if remove { return fmt.Errorf("明细不存在") }
			if len(lines) >= 500 { return fmt.Errorf("单个订单最多500条明细") }
			line.OrderID = order.ID
			for _, item := range lines { line.LineNo = max(line.LineNo, item.LineNo) }
			line.LineNo++
		}
		plans, err := odm_model.ListProjectOrderShipmentPlans(tx, order.ID)
		if err != nil { return err }
		var allocated int64
		for _, plan := range plans { if plan.OrderLineID == line.ID { allocated += plan.Quantity } }
		if remove {
			if len(lines) <= 1 { return fmt.Errorf("订单至少保留一条明细") }
			if allocated > 0 { return fmt.Errorf("请先移除该明细的发货计划") }
			if _, err = db.GetEngine(tx).ID(line.ID).Delete(new(odm_model.ProjectOrderLine)); err != nil { return err }
			return refreshOrderTotals(tx, order)
		}
		if input.Quantity < allocated {
			return fmt.Errorf("明细数量不得少于已计划数量")
		}
		if err = applyOrderLine(tx, doer, order, line, input); err != nil {
			return err
		}
		if lineID == 0 { _, err = db.GetEngine(tx).Insert(line) } else {
			_, err = db.GetEngine(tx).ID(line.ID).Cols("customer_po", "item_type", "product_code", "product_name", "specification", "unit", "quantity", "unit_price_units", "original_price_units", "amount_fen", "expected_delivery_at", "remark", "lead_id", "release_id", "release_price_tier_id", "deal_snapshot").Update(line)
		}
		if err != nil { return err }
		return refreshOrderTotals(tx, order)
	})
}

type OrderShipmentPlanInput struct {
	OrderLineID, Quantity int64
	PlannedShipAt, PlannedArrivalAt, ShippingMethod, SupplyType, Warehouse, ShippingAddress, Remark string
}

func SaveProjectOrderShipmentPlan(ctx context.Context, projectID, orderID, planID, actorID, revision int64, input OrderShipmentPlanInput, remove bool) error {
	return mutateProjectOrder(ctx, projectID, orderID, actorID, revision, func(tx context.Context, order *odm_model.ProjectOrder) error {
		if order.OrderStatus == odm_model.ProjectOrderStatusCancelled || order.OrderStatus == odm_model.ProjectOrderStatusDelivered { return fmt.Errorf("已取消或已交付订单不能修改发货计划") }
		plans, err := odm_model.ListProjectOrderShipmentPlans(tx, order.ID)
		if err != nil { return err }
		plan := new(odm_model.ProjectOrderShipmentPlan)
		if planID > 0 {
			found := false
			for _, item := range plans { if item.ID == planID { plan = item; found = true; break } }
			if !found { return fmt.Errorf("发货计划不属于当前订单") }
		} else if remove { return fmt.Errorf("发货计划不存在") }
		deliveries, err := odm_model.ListOrderDeliveries(tx, []int64{order.ID})
		if err != nil { return err }
		var shipped int64
		for _, d := range deliveries[order.ID] { if d.ShipmentPlanID == plan.ID && plan.ID > 0 { shipped += d.Quantity } }
		if remove {
			if shipped > 0 { return fmt.Errorf("已有实际发货的计划不能删除") }
			_, err = db.GetEngine(tx).ID(plan.ID).Delete(new(odm_model.ProjectOrderShipmentPlan))
			return err
		}
		if shipped > 0 { return fmt.Errorf("已有实际发货的计划已锁定") }
		lines, err := odm_model.ListProjectOrderLines(tx, order.ID)
		if err != nil { return err }
		var line *odm_model.ProjectOrderLine
		for _, item := range lines { if item.ID == input.OrderLineID { line = item; break } }
		if line == nil { return fmt.Errorf("请选择当前订单的明细") }
		var allocated, directShipped int64
		for _, item := range plans { if item.ID != plan.ID && item.OrderLineID == line.ID { allocated += item.Quantity } }
		for _, d := range deliveries[order.ID] { if d.OrderLineID == line.ID && d.ShipmentPlanID == 0 { directShipped += d.Quantity } }
		if input.Quantity <= 0 || input.Quantity > line.Quantity-allocated-directShipped { return fmt.Errorf("计划数量必须大于零，且累计不能超过明细未分配数量") }
		plan.PlannedShipAt, err = ParseDate(input.PlannedShipAt)
		if err != nil || plan.PlannedShipAt.IsZero() { return fmt.Errorf("请填写有效预发货日") }
		plan.PlannedArrivalAt, err = ParseDate(input.PlannedArrivalAt)
		if err != nil { return err }
		if !plan.PlannedArrivalAt.IsZero() && plan.PlannedArrivalAt.Before(plan.PlannedShipAt) { return fmt.Errorf("预交货日不能早于预发货日") }
		fields := []struct { dst *string; value string; limit int }{
			{&plan.ShippingMethod, input.ShippingMethod, 100}, {&plan.SupplyType, input.SupplyType, 100},
			{&plan.Warehouse, input.Warehouse, 100}, {&plan.ShippingAddress, input.ShippingAddress, 500}, {&plan.Remark, input.Remark, 5000},
		}
		for _, f := range fields { v, e := orderText(f.value, f.limit); if e != nil { return e }; *f.dst = v }
		plan.OrderID, plan.OrderLineID, plan.Quantity = order.ID, line.ID, input.Quantity
		if plan.ShippingMethod == "" { plan.ShippingMethod = order.ShippingMethod }
		if plan.ShippingAddress == "" { plan.ShippingAddress = order.ShippingAddress }
		if planID == 0 {
			if len(plans) >= 1000 { return fmt.Errorf("单个订单最多1000条发货计划") }
			plan.PlanCode, err = nextSerialCode(tx, "FHJH")
			if err != nil { return err }
			plan.CreatedBy = actorID
			_, err = db.GetEngine(tx).Insert(plan)
		} else {
			_, err = db.GetEngine(tx).ID(plan.ID).Cols("order_line_id", "quantity", "planned_ship_at", "planned_arrival_at", "shipping_method", "supply_type", "warehouse", "shipping_address", "remark").Update(plan)
		}
		return err
	})
}

type OrderLineView struct {
	*odm_model.ProjectOrderLine
	TypeLabel, UnitPriceText, OriginalPriceText, AmountText string
	SourceValue, SourceLabel string
	Deal *OrderLineDealSnapshot
	PlannedQuantity, ShippedQuantity, UnplannedQuantity int64
}

type OrderShipmentPlanView struct {
	*odm_model.ProjectOrderShipmentPlan
	LineNo int64
	ProductName, StatusLabel string
	ShippedQuantity, RemainingQuantity int64
}

type OrderDeliveryView struct {
	*odm_model.ProjectOrderDelivery
	LineNo int64
	ProductName, PlanCode string
}

type ProjectOrderDetailView struct {
	*odm_model.ProjectOrder
	Project *odm_model.Project
	Lines []*OrderLineView
	Plans []*OrderShipmentPlanView
	Deliveries []*OrderDeliveryView
	Payments []*ProjectOrderPaymentView
	StatusLabel, AmountText, BaseAmountText, ExchangeRateText, DepositRateText, BalanceRateText string
	ReceivedAmountText, OutstandingAmountText string
	GoodsQuantity, GiftQuantity, ShippedQuantity, RemainingQuantity, PlannedQuantity, UnplannedQuantity int64
	HasActivity, CanEditLines, CanManage bool
	PriceSources []*OrderPriceSource
}

func GetProjectOrderDetail(ctx context.Context, doer *user_model.User, projectID, orderID int64) (*ProjectOrderDetailView, error) {
	if err := EnsureCanReadProject(ctx, doer, projectID); err != nil { return nil, err }
	order, err := odm_model.GetProjectOrderByID(ctx, orderID)
	if err != nil { return nil, err }
	if order.ProjectID != projectID { return nil, fmt.Errorf("订单不属于当前机会点") }
	project, err := odm_model.GetProjectByID(ctx, projectID)
	if err != nil { return nil, err }
	lines, err := odm_model.ListProjectOrderLines(ctx, orderID)
	if err != nil { return nil, err }
	plans, err := odm_model.ListProjectOrderShipmentPlans(ctx, orderID)
	if err != nil { return nil, err }
	deliveries, err := odm_model.ListOrderDeliveries(ctx, []int64{orderID})
	if err != nil { return nil, err }
	payments, err := odm_model.ListOrderPayments(ctx, []int64{orderID})
	if err != nil { return nil, err }
	view := &ProjectOrderDetailView{ProjectOrder: order, Project: project, StatusLabel: projectOrderStatusLabels[order.OrderStatus], AmountText: FormatFen(order.CurrencyAmountFen), BaseAmountText: FormatFen(order.AmountFen), ExchangeRateText: orderScaled(order.ExchangeRateMicros, 6), DepositRateText: orderScaled(order.DepositRateBp, 2), BalanceRateText: orderScaled(10000-order.DepositRateBp, 2)}
	for _, d := range deliveries[orderID] { view.Deliveries = append(view.Deliveries, &OrderDeliveryView{ProjectOrderDelivery:d}) }
	var received int64
	for _, p := range payments[orderID] { received += p.AmountFen; view.Payments = append(view.Payments, &ProjectOrderPaymentView{ProjectOrderPayment: p, AmountText: FormatFen(p.AmountFen)}) }
	view.ReceivedAmountText, view.OutstandingAmountText = FormatFen(received), FormatFen(max(int64(0), order.AmountFen-received))
	view.HasActivity = len(view.Deliveries) > 0 || len(view.Payments) > 0
	view.CanManage = order.OrderStatus != odm_model.ProjectOrderStatusCancelled && order.OrderStatus != odm_model.ProjectOrderStatusDelivered && project.IsApproved
	view.CanEditLines = view.CanManage && !view.HasActivity && order.LeadID > 0
	for _, d := range view.Deliveries { view.ShippedQuantity += d.Quantity }
	lineViews := make(map[int64]*OrderLineView, len(lines))
	for _, line := range lines {
		deal := parseDealSnapshot(line.DealSnapshot)
		v := &OrderLineView{ProjectOrderLine: line, TypeLabel: map[string]string{"goods":"商品", "gift":"赠品", "sample":"样品"}[line.ItemType], UnitPriceText: orderScaled(line.UnitPriceUnits, 4), OriginalPriceText: orderScaled(line.OriginalPriceUnits, 4), AmountText: FormatFen(line.AmountFen), Deal: deal, SourceValue: goodsSourceValue(line.LeadID, line.ReleasePriceTierID), SourceLabel: orderLineSourceLabel(deal, line)}
		for _, d := range view.Deliveries { if d.OrderLineID == line.ID { v.ShippedQuantity += d.Quantity } }
		switch line.ItemType { case "goods": view.GoodsQuantity += line.Quantity; case "gift": view.GiftQuantity += line.Quantity }
		view.Lines = append(view.Lines, v); lineViews[line.ID] = v
	}
	for _, plan := range plans {
		v := &OrderShipmentPlanView{ProjectOrderShipmentPlan: plan, StatusLabel: "待发货"}
		if line := lineViews[plan.OrderLineID]; line != nil { line.PlannedQuantity += plan.Quantity; v.LineNo, v.ProductName = line.LineNo, line.ProductName }
		for _, d := range view.Deliveries { if d.ShipmentPlanID == plan.ID { v.ShippedQuantity += d.Quantity } }
		v.RemainingQuantity = max(int64(0), plan.Quantity-v.ShippedQuantity)
		if v.ShippedQuantity > 0 { v.StatusLabel = "部分发货" }
		if v.RemainingQuantity == 0 { v.StatusLabel = "已发货" }
		view.Plans = append(view.Plans, v); view.PlannedQuantity += plan.Quantity
	}
	for _, line := range view.Lines {
		directShipped := int64(0)
		for _, d := range view.Deliveries { if d.OrderLineID == line.ID && d.ShipmentPlanID == 0 { directShipped += d.Quantity } }
		line.UnplannedQuantity = max(int64(0), line.Quantity-line.PlannedQuantity-directShipped)
		view.UnplannedQuantity += line.UnplannedQuantity
	}
	for _, d := range view.Deliveries {
		if line := lineViews[d.OrderLineID]; line != nil { d.LineNo, d.ProductName = line.LineNo, line.ProductName }
		for _, plan := range plans { if d.ShipmentPlanID == plan.ID { d.PlanCode = plan.PlanCode; break } }
	}
	view.RemainingQuantity = max(int64(0), order.Quantity-view.ShippedQuantity)
	if view.CanEditLines {
		lead, leadErr := odm_model.GetLeadByID(ctx, order.LeadID)
		if leadErr != nil || lead.ProjectID != projectID {
			view.CanEditLines = false
		} else {
			view.CanEditLines, err = CanReadLead(ctx, doer, lead)
			if err != nil { return nil, err }
			if view.CanEditLines {
				view.PriceSources, err = ListLeadOrderPriceSources(ctx, doer, order.LeadID)
				if err != nil { return nil, err }
			}
		}
	}
	return view, nil
}
