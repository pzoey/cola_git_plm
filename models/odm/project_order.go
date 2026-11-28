// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"time"

	"gitea.dev/models/db"
)

// ProjectOrderLine describes the commercial agreement. Prices are in 1/10000
// of the order currency; AmountFen is rounded to its minor unit per line.
type ProjectOrderLine struct {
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
	// T12: a goods line references a lead, a formal release and one of its
	// frozen price tiers, and keeps a commercial snapshot. Gift and sample
	// lines leave these at 0 / empty. Historical lines are not backfilled.
	LeadID             int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ReleaseID          int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ReleasePriceTierID int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	DealSnapshot       string `xorm:"TEXT"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (ProjectOrderLine) TableName() string { return "odm_project_order_line" }

// ProjectOrderShipmentPlan allocates one order line to a shipment batch.
// Actual quantities are derived from immutable delivery records, never plans.
type ProjectOrderShipmentPlan struct {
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

func (ProjectOrderShipmentPlan) TableName() string { return "odm_project_order_shipment_plan" }

func init() {
	db.RegisterModel(new(ProjectOrderLine))
	db.RegisterModel(new(ProjectOrderShipmentPlan))
}

func ListProjectOrderLines(ctx context.Context, orderID int64) ([]*ProjectOrderLine, error) {
	items := make([]*ProjectOrderLine, 0)
	err := db.GetEngine(ctx).Where("order_id = ?", orderID).Asc("line_no", "id").Find(&items)
	return items, err
}

func ListProjectOrderShipmentPlans(ctx context.Context, orderID int64) ([]*ProjectOrderShipmentPlan, error) {
	items := make([]*ProjectOrderShipmentPlan, 0)
	err := db.GetEngine(ctx).Where("order_id = ?", orderID).Asc("planned_ship_at", "id").Find(&items)
	return items, err
}
