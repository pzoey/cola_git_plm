// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type productEngineeringReservationV470 struct {
	PendingRepoID int64 `xorm:"NOT NULL DEFAULT 0"`
}

func (productEngineeringReservationV470) TableName() string { return "odm_product" }

type schemeEngineeringReservationV470 struct {
	PendingBranchBaseSHA  string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	PendingBranchSourceID int64  `xorm:"NOT NULL DEFAULT 0"`
}

func (schemeEngineeringReservationV470) TableName() string { return "odm_product_version" }

func AddODMEngineeringReservations(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(productEngineeringReservationV470), new(schemeEngineeringReservationV470))
	return err
}
