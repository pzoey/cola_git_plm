// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type ProjectOrderV418 struct {
	CustomerID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CustomerName string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	CustomerPO string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	ContactName string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	ContactPhone string `xorm:"VARCHAR(50) NOT NULL DEFAULT ''"`
	ShippingAddress string `xorm:"VARCHAR(500) NOT NULL DEFAULT ''"`
	PaymentTerms string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	ShippingMethod string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	InvoiceType string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	Currency string `xorm:"VARCHAR(10) NOT NULL DEFAULT 'CNY'"`
	ExchangeRateMicros int64 `xorm:"NOT NULL DEFAULT 1000000"`
	DepositRateBp int64 `xorm:"NOT NULL DEFAULT 0"`
	PriceListName string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	FSCNote string `xorm:"TEXT"`
	ImportantNote string `xorm:"TEXT"`
	CurrencyAmountFen int64 `xorm:"NOT NULL DEFAULT 0"`
	Revision int64 `xorm:"NOT NULL DEFAULT 0"`
	ID          int64     `xorm:"pk autoincr"`
	ProjectID   int64     `xorm:"NOT NULL INDEX"`
	OrderCode   string    `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	OrderName   string    `xorm:"VARCHAR(255)"`
	Quantity    int64     `xorm:"NOT NULL DEFAULT 0"`
	AmountFen   int64     `xorm:"NOT NULL DEFAULT 0"`
	OrderStatus string    `xorm:"VARCHAR(30) NOT NULL"`
	OrderedAt   time.Time `xorm:"DATETIME"`
	Remark      string    `xorm:"VARCHAR(500)"`
	CreatedBy   int64     `xorm:"NOT NULL"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (ProjectOrderV418) TableName() string { return "odm_project_order" }

type ProjectOrderDeliveryV418 struct {
	OrderLineID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ShipmentPlanID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ID             int64     `xorm:"pk autoincr"`
	OrderID        int64     `xorm:"NOT NULL INDEX"`
	DeliveryNo     string    `xorm:"VARCHAR(64)"`
	Quantity       int64     `xorm:"NOT NULL DEFAULT 0"`
	DeliveryAt     time.Time `xorm:"DATETIME"`
	AcceptedAt     time.Time `xorm:"DATETIME"`
	DeliveryStatus string    `xorm:"VARCHAR(24) NOT NULL INDEX"`
	Remark         string    `xorm:"TEXT"`
	CreatedBy      int64     `xorm:"NOT NULL"`
	CreatedAt      time.Time `xorm:"created"`
}

func (ProjectOrderDeliveryV418) TableName() string { return "odm_project_order_delivery" }

type ProjectOrderLineV418 struct {
	ID int64 `xorm:"pk autoincr"`
	OrderID int64 `xorm:"NOT NULL INDEX UNIQUE(order_line_no)"`
	LineNo int64 `xorm:"NOT NULL UNIQUE(order_line_no)"`
	CustomerPO string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	ItemType string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'goods'"`
	ProductCode string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	ProductName string `xorm:"VARCHAR(255) NOT NULL"`
	Specification string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Unit string `xorm:"VARCHAR(20) NOT NULL DEFAULT '件'"`
	Quantity int64 `xorm:"NOT NULL DEFAULT 0"`
	UnitPriceUnits int64 `xorm:"NOT NULL DEFAULT 0"`
	OriginalPriceUnits int64 `xorm:"NOT NULL DEFAULT 0"`
	AmountFen int64 `xorm:"NOT NULL DEFAULT 0"`
	Remark string `xorm:"TEXT"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (ProjectOrderLineV418) TableName() string { return "odm_project_order_line" }

type ProjectOrderShipmentPlanV418 struct {
	ID int64 `xorm:"pk autoincr"`
	OrderID int64 `xorm:"NOT NULL INDEX"`
	OrderLineID int64 `xorm:"NOT NULL INDEX"`
	PlanCode string `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	Quantity int64 `xorm:"NOT NULL DEFAULT 0"`
	PlannedShipAt time.Time `xorm:"DATETIME"`
	PlannedArrivalAt time.Time `xorm:"DATETIME"`
	ShippingMethod string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	SupplyType string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	Warehouse string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	ShippingAddress string `xorm:"VARCHAR(500) NOT NULL DEFAULT ''"`
	Remark string `xorm:"TEXT"`
	CreatedBy int64 `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (ProjectOrderShipmentPlanV418) TableName() string { return "odm_project_order_shipment_plan" }

// AddODMOrderDetailsAndShipmentPlans keeps historical totals/actual records;
// it never invents product lines or planned shipments for legacy orders.
func AddODMOrderDetailsAndShipmentPlans(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices:true}, new(ProjectOrderV418), new(ProjectOrderDeliveryV418), new(ProjectOrderLineV418), new(ProjectOrderShipmentPlanV418)); err != nil { return err }
	if _, err := x.Exec("UPDATE odm_project_order SET currency_amount_fen = amount_fen WHERE currency = 'CNY' AND currency_amount_fen = 0"); err != nil { return err }
	if _, err := x.Exec("UPDATE odm_project_order SET customer_id = COALESCE((SELECT customer_id FROM odm_project WHERE odm_project.id = odm_project_order.project_id), 0), customer_name = COALESCE((SELECT customer_name FROM odm_project WHERE odm_project.id = odm_project_order.project_id), '') WHERE customer_id = 0 AND customer_name = ''"); err != nil { return err }
	return nil
}
