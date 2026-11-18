// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
)

type odmProjectOrderDeliveryV380 struct {
	ID int64 `xorm:"pk autoincr"`
	OrderID int64 `xorm:"NOT NULL INDEX"`
	DeliveryNo string `xorm:"VARCHAR(64)"`
	Quantity int64 `xorm:"NOT NULL DEFAULT 0"`
	DeliveryAt time.Time `xorm:"DATETIME"`
	AcceptedAt time.Time `xorm:"DATETIME"`
	DeliveryStatus string `xorm:"VARCHAR(24) NOT NULL INDEX"`
	Remark string `xorm:"TEXT"`
	CreatedBy int64 `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
}
func (odmProjectOrderDeliveryV380) TableName() string { return "odm_project_order_delivery" }

type odmProjectOrderPaymentV380 struct {
	ID int64 `xorm:"pk autoincr"`
	OrderID int64 `xorm:"NOT NULL INDEX"`
	AmountFen int64 `xorm:"NOT NULL DEFAULT 0"`
	PaidAt time.Time `xorm:"DATETIME"`
	PaymentMethod string `xorm:"VARCHAR(40)"`
	ReferenceNo string `xorm:"VARCHAR(100)"`
	Remark string `xorm:"TEXT"`
	CreatedBy int64 `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
}
func (odmProjectOrderPaymentV380) TableName() string { return "odm_project_order_payment" }

func AddODMProjectOrderSettlement(_ context.Context, x base.EngineMigration) error {
	return x.Sync(new(odmProjectOrderDeliveryV380), new(odmProjectOrderPaymentV380))
}
