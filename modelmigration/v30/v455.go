// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
)

func AddODMPacking(_ context.Context, x base.EngineMigration) error {
	type ODMPackingSettings struct {
		ID             int64 `xorm:"pk"`
		InnerCapacity  int
		OuterCapacity  int
		PalletCapacity int
		Revision       int64
	}
	type ODMPackingOrder struct {
		ID        int64  `xorm:"pk autoincr"`
		Number    string `xorm:"VARCHAR(128) NOT NULL UNIQUE"`
		ValidFrom string `xorm:"VARCHAR(10) NOT NULL"`
		ValidTo   string `xorm:"VARCHAR(10) NOT NULL"`
		Enabled   bool   `xorm:"NOT NULL"`
	}
	type ODMPackingUnit struct {
		ID          int64  `xorm:"pk autoincr"`
		Code        string `xorm:"VARCHAR(512) NOT NULL"`
		CodeHash    string `xorm:"CHAR(64) NOT NULL UNIQUE"`
		Kind        string `xorm:"VARCHAR(16) NOT NULL"`
		ParentID    int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
		Capacity    int    `xorm:"NOT NULL DEFAULT 0"`
		OrderID     int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
		OrderNumber string `xorm:"VARCHAR(128)"`
		ValidFrom   string `xorm:"VARCHAR(10)"`
		ValidTo     string `xorm:"VARCHAR(10)"`
		CreatedAt   time.Time
		PackedAt    time.Time
		PackedBy    int64 `xorm:"NOT NULL DEFAULT 0"`
		Returned    bool  `xorm:"NOT NULL DEFAULT false"`
		ReturnedAt  time.Time
		ReturnedBy  int64 `xorm:"NOT NULL DEFAULT 0"`
	}
	return x.Sync(new(ODMPackingSettings), new(ODMPackingOrder), new(ODMPackingUnit))
}
