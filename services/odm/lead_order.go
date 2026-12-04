// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

func applyOrderLine(ctx context.Context, doer *user_model.User, order *odm_model.ProjectOrder, line *odm_model.ProjectOrderLine, input OrderLineInput) error {
	if input.ItemType != "goods" && input.ItemType != "gift" {
		return fmt.Errorf("类型只能选择商品或赠品")
	}
	if input.Quantity <= 0 || input.Quantity > 1000000000 {
		return fmt.Errorf("数量必须大于零且不超过10亿")
	}
	delivery, err := ParseDate(input.ExpectedDelivery)
	if err != nil || delivery.IsZero() {
		return fmt.Errorf("请填写有效的期望交期")
	}
	line.Remark, err = orderText(input.Remark, 5000)
	if err != nil {
		return err
	}
	line.Unit, line.ItemType, line.Quantity, line.ExpectedDeliveryAt = "件", input.ItemType, input.Quantity, delivery
	if err = bindOrderLineSource(ctx, doer, order, line, input); err != nil {
		return err
	}
	line.AmountFen, err = orderMultiply(line.UnitPriceUnits, line.Quantity, 100)
	return err
}

// CreateLeadOrder saves the header, all lines and calculated totals atomically.
func CreateLeadOrder(ctx context.Context, doer *user_model.User, leadID int64, code string, header OrderHeaderInput, inputs []OrderLineInput) error {
	if len(inputs) == 0 || len(inputs) > 500 {
		return fmt.Errorf("订单须填写1至500条明细")
	}
	if header.OrderStatus != odm_model.ProjectOrderStatusDraft && header.OrderStatus != odm_model.ProjectOrderStatusConfirmed {
		return fmt.Errorf("新订单状态只能为草稿或已确认")
	}
	lead, err := GetReadableLead(ctx, doer, leadID)
	if err != nil {
		return err
	}
	if lead.ProjectID <= 0 || lead.ProductID <= 0 {
		return fmt.Errorf("请先确认线索归属机会点并绑定产品仓库")
	}
	if err = ensureOrderProjectWritable(ctx, lead.ProjectID, doer.ID); err != nil {
		return err
	}
	code, err = orderText(strings.ToUpper(code), 64)
	if err != nil {
		return err
	}
	orderedAt, err := ParseDate(header.OrderedAt)
	if err != nil || orderedAt.IsZero() {
		return fmt.Errorf("请填写有效下单日期")
	}
	order := &odm_model.ProjectOrder{
		LeadID: lead.ID, ProjectID: lead.ProjectID, CustomerID: lead.CustomerID,
		OrderCode: code, OrderStatus: header.OrderStatus, OrderedAt: orderedAt, CreatedBy: doer.ID,
	}
	order.OrderName, err = orderText(header.OrderName, 255)
	if err != nil {
		return err
	}
	order.Remark, err = orderText(header.Remark, 500)
	if err != nil {
		return err
	}
	if err = applyOrderCommercial(order, header.OrderCommercialInput); err != nil {
		return err
	}
	if order.CustomerID > 0 {
		customer, err := odm_model.GetCustomerByID(ctx, order.CustomerID)
		if err != nil {
			return err
		}
		order.CustomerName = customer.CustomerName
	}
	if order.ContactName == "" && order.ContactPhone == "" && order.CustomerID > 0 {
		contact, err := odm_model.GetPrimaryCustomerContact(ctx, order.CustomerID)
		if err != nil {
			return err
		}
		if contact != nil {
			order.ContactName, order.ContactPhone = contact.Name, contact.Phone
		}
	}
	return db.WithTx(ctx, func(tx context.Context) error {
		lines := make([]*odm_model.ProjectOrderLine, 0, len(inputs))
		for i, input := range inputs {
			line := &odm_model.ProjectOrderLine{LineNo: int64(i + 1)}
			if err := applyOrderLine(tx, doer, order, line, input); err != nil {
				return fmt.Errorf("第%d行：%w", i+1, err)
			}
			lines = append(lines, line)
		}
		if order.OrderCode == "" {
			var err error
			order.OrderCode, err = nextSerialCode(tx, "ORD")
			if err != nil {
				return err
			}
		}
		if order.OrderName == "" {
			order.OrderName = order.OrderCode
		}
		if err := odm_model.InsertProjectOrder(tx, order); err != nil {
			return err
		}
		for _, line := range lines {
			line.OrderID = order.ID
			if _, err := db.GetEngine(tx).Insert(line); err != nil {
				return err
			}
		}
		return refreshOrderTotals(tx, order)
	})
}
