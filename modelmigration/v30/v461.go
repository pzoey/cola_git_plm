// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type bomEstimateV461 struct {
	EstimatedUnitPrice string `xorm:"VARCHAR(24) NOT NULL DEFAULT ''"`
}

func (bomEstimateV461) TableName() string { return "odm_bom" }

func AddODMBOMEstimatedUnitPrice(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(bomEstimateV461))
	return err
}
