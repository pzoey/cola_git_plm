// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type packingTaskV456 struct {
	ID             int64  `xorm:"pk autoincr"`
	OrderNumber    string `xorm:"VARCHAR(128) NOT NULL unique(task_key)"`
	ProductName    string `xorm:"VARCHAR(128) NOT NULL unique(task_key)"`
	Batch          string `xorm:"VARCHAR(128) NOT NULL unique(task_key)"`
	Quantity       int64  `xorm:"NOT NULL"`
	ValidFrom      string `xorm:"VARCHAR(10) NOT NULL"`
	ValidTo        string `xorm:"VARCHAR(10) NOT NULL"`
	InnerCapacity  int    `xorm:"NOT NULL"`
	OuterCapacity  int    `xorm:"NOT NULL"`
	PalletCapacity int    `xorm:"NOT NULL"`
}

func (packingTaskV456) TableName() string { return "odm_packing_task" }

type packingUnitV456 struct {
	ID     int64 `xorm:"pk autoincr"`
	TaskID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
}

func (packingUnitV456) TableName() string { return "odm_packing_unit" }

func AddODMPackingTasks(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(packingTaskV456), new(packingUnitV456))
	return err
}
