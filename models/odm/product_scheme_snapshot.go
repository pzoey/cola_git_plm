// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"time"

	"gitea.dev/models/db"
)

// ProductSchemeSnapshot records business changes independently of Git history.
// It never represents a Commit Workspace, a Git commit, or a formal release.
type ProductSchemeSnapshot struct {
	ID               int64     `xorm:"pk autoincr"`
	ProductVersionID int64     `xorm:"NOT NULL INDEX"`
	Operation        string    `xorm:"VARCHAR(24) NOT NULL"`
	Description      string    `xorm:"TEXT NOT NULL"`
	BeforeData       string    `xorm:"LONGTEXT NOT NULL"`
	AfterData        string    `xorm:"LONGTEXT NOT NULL"`
	CreatedBy        int64     `xorm:"NOT NULL"`
	CreatedAt        time.Time `xorm:"created"`
}

func (ProductSchemeSnapshot) TableName() string { return "odm_product_scheme_snapshot" }

func init() {
	db.RegisterModel(new(ProductSchemeSnapshot))
}
