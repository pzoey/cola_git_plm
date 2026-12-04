// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type orderLeadV460 struct {
	LeadID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
}

func (orderLeadV460) TableName() string { return "odm_project_order" }

type orderLineExpectedDeliveryV460 struct {
	ExpectedDeliveryAt time.Time `xorm:"DATETIME"`
}

func (orderLineExpectedDeliveryV460) TableName() string { return "odm_project_order_line" }

func AddODMOrderLeadAndExpectedDelivery(_ context.Context, x base.EngineMigration) error {
	// Legacy orders have no header lead and remain visible in existing lists.
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(orderLeadV460), new(orderLineExpectedDeliveryV460))
	return err
}
