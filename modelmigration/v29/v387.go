// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type requirementTypeV387 struct {
	ID          int64     `xorm:"pk autoincr"`
	Name        string    `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Description string    `xorm:"TEXT"`
	Status      string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled'"`
	SortOrder   int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (requirementTypeV387) TableName() string { return "odm_requirement_type" }

// AddODMRequirementTypes preserves the existing requirement_type string column.
// Historical free-text values remain readable and are not silently classified.
func AddODMRequirementTypes(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(requirementTypeV387))
	return err
}
