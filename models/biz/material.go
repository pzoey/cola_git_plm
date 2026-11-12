// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package biz

import (
	"gitea.dev/models/db"
	"gitea.dev/modules/timeutil"
)

type Material struct {
	ID          int64              `xorm:"pk autoincr"`
	OrgID       int64              `xorm:"UNIQUE(org_code) INDEX NOT NULL"`
	Code        string             `xorm:"VARCHAR(64) UNIQUE(org_code) NOT NULL"`
	Name        string             `xorm:"VARCHAR(255) NOT NULL"`
	Category    string             `xorm:"VARCHAR(64)"`
	Spec        string             `xorm:"VARCHAR(255)"`
	Unit        string             `xorm:"VARCHAR(32) NOT NULL"`
	Notes       string             `xorm:"TEXT"`
	Disabled    bool               `xorm:"NOT NULL DEFAULT false"`
	Version     int64              `xorm:"NOT NULL DEFAULT 1"`
	CreatedUnix timeutil.TimeStamp `xorm:"created NOT NULL"`
	UpdatedUnix timeutil.TimeStamp `xorm:"updated NOT NULL"`
}

func (*Material) TableName() string {
	return "biz_material"
}

func init() {
	db.RegisterModel(new(Material))
}
