// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
)

type digitalEmployeeV398 struct {
	ID        int64     `xorm:"pk autoincr"`
	UserID    int64     `xorm:"NOT NULL UNIQUE"`
	Enabled   bool      `xorm:"NOT NULL DEFAULT false"`
	Name      string    `xorm:"VARCHAR(255) NOT NULL"`
	Summary   string    `xorm:"TEXT"`
	Skills    string    `xorm:"TEXT"`
	Scenarios string    `xorm:"TEXT"`
	Notes     string    `xorm:"TEXT"`
	UpdatedBy int64
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (digitalEmployeeV398) TableName() string { return "odm_digital_employee" }

func AddODMDigitalEmployee(_ context.Context, x base.EngineMigration) error {
	return x.Sync(new(digitalEmployeeV398))
}
