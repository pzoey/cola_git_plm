// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package biz

import (
	"gitea.dev/models/db"
	"gitea.dev/modules/timeutil"
)

type Product struct {
	ID          int64              `xorm:"pk autoincr"`
	OrgID       int64              `xorm:"UNIQUE(org_code) INDEX NOT NULL"`
	RepoID      int64              `xorm:"UNIQUE NOT NULL"`
	Code        string             `xorm:"VARCHAR(64) UNIQUE(org_code) NOT NULL"`
	Name        string             `xorm:"VARCHAR(255) NOT NULL"`
	Category    string             `xorm:"VARCHAR(64)"`
	OwnerID     int64              `xorm:"INDEX NOT NULL"`
	Version     int64              `xorm:"NOT NULL DEFAULT 1"`
	CreatedUnix timeutil.TimeStamp `xorm:"created NOT NULL"`
	UpdatedUnix timeutil.TimeStamp `xorm:"updated NOT NULL"`
}

func (*Product) TableName() string {
	return "biz_product"
}

func init() {
	db.RegisterModel(new(Product))
}
