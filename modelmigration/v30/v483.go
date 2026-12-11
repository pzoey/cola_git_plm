// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type leadV483 struct {
	CustomerDemand           string     `xorm:"TEXT"`
	CustomerTargetLaunchDate *time.Time `xorm:"DATETIME"`
	CustomerConstraints      string     `xorm:"TEXT"`
	ReferenceNote            string     `xorm:"TEXT"`
	TargetPriceNote          string     `xorm:"TEXT"`
	QuantityNote             string     `xorm:"TEXT"`
}

func (leadV483) TableName() string { return "odm_lead" }

// AddODMLeadReviewDemandFields adds the customer demand, target launch date,
// constraints, reference and commercial term notes that the T34 lead
// creation page collects. Existing leads keep empty values; nothing is
// backfilled.
func AddODMLeadReviewDemandFields(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{
		IgnoreConstrains:  true,
		IgnoreDropIndices: true, // the bean only describes the new columns
	}, new(leadV483))
	return err
}
