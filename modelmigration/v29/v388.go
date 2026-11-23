// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type customerV388 struct {
	ID      int64 `xorm:"pk autoincr"`
	OwnerID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
}

func (customerV388) TableName() string { return "odm_customer" }

type customerTeamMemberV388 struct {
	ID         int64     `xorm:"pk autoincr"`
	CustomerID int64     `xorm:"NOT NULL UNIQUE(customer_user)"`
	UserID     int64     `xorm:"NOT NULL INDEX UNIQUE(customer_user)"`
	CreatedAt  time.Time `xorm:"created"`
}

func (customerTeamMemberV388) TableName() string { return "odm_customer_team_member" }

// AddODMCustomerTeam leaves existing customers unassigned and preserves all
// customer, requirement and project data. It is safe to retry after interruption.
func AddODMCustomerTeam(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(customerV388), new(customerTeamMemberV388))
	return err
}
