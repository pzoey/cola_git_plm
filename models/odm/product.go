// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/models/db"
)

type Product struct {
	ID int64 `xorm:"pk autoincr"`

	RepoID int64 `xorm:"NOT NULL UNIQUE"`

	ProductCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	ProductName string `xorm:"VARCHAR(255) NOT NULL"`
	CategoryID  int64  `xorm:"NOT NULL"`
	Description string `xorm:"TEXT"`

	ProductStatus string `xorm:"VARCHAR(30) NOT NULL"`

	CreatedBy int64     `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	CategoryName string `xorm:"-"`
	RepoName     string `xorm:"-"`
	RepoLink     string `xorm:"-"`
}

func (Product) TableName() string {
	return "odm_product"
}

func init() {
	db.RegisterModel(new(Product))
}
