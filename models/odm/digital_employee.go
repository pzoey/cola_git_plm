// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/models/db"
)

// DigitalEmployee describes an existing login account; it does not grant permissions.
type DigitalEmployee struct {
	ID        int64     `json:"id" xorm:"pk autoincr"`
	UserID    int64     `json:"user_id" xorm:"NOT NULL UNIQUE"`
	Enabled   bool      `json:"enabled" xorm:"NOT NULL DEFAULT false"`
	Name      string    `json:"name" xorm:"VARCHAR(255) NOT NULL"`
	Summary   string    `json:"summary" xorm:"TEXT"`
	Skills    string    `json:"skills" xorm:"TEXT"`
	Scenarios string    `json:"scenarios" xorm:"TEXT"`
	Notes     string    `json:"notes" xorm:"TEXT"`
	UpdatedBy int64     `json:"updated_by"`
	CreatedAt time.Time `json:"created_at" xorm:"created"`
	UpdatedAt time.Time `json:"updated_at" xorm:"updated"`
}

func (DigitalEmployee) TableName() string { return "odm_digital_employee" }

func init() {
	db.RegisterModel(new(DigitalEmployee))
}
