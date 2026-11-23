// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"time"

	"gitea.dev/models/db"
)

// CustomerTeamMember is a business relationship, independent of Gitea teams.
// Customer.OwnerID is stored separately and is not implied by membership.
type CustomerTeamMember struct {
	ID         int64     `xorm:"pk autoincr"`
	CustomerID int64     `xorm:"NOT NULL UNIQUE(customer_user)"`
	UserID     int64     `xorm:"NOT NULL INDEX UNIQUE(customer_user)"`
	CreatedAt  time.Time `xorm:"created"`
}

func (CustomerTeamMember) TableName() string { return "odm_customer_team_member" }

func init() {
	db.RegisterModel(new(CustomerTeamMember))
}

func ListCustomerTeamMembers(ctx context.Context, customerID int64) ([]*CustomerTeamMember, error) {
	members := make([]*CustomerTeamMember, 0)
	err := db.GetEngine(ctx).Where("customer_id = ?", customerID).Asc("id").Find(&members)
	return members, err
}

func HasCustomerTeamMember(ctx context.Context, customerID, userID int64) (bool, error) {
	return db.GetEngine(ctx).Where("customer_id = ? AND user_id = ?", customerID, userID).Exist(new(CustomerTeamMember))
}
