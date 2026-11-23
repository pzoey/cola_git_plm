// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type requirementFollowupV390 struct {
	ID                int64  `xorm:"pk autoincr"`
	FollowupTypeID    int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	FollowupTypeName  string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	StatusBefore      string `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	StatusAfter       string `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
}

func (requirementFollowupV390) TableName() string { return "odm_requirement_followup" }

type requirementFollowupTypeV390 struct {
	ID          int64     `xorm:"pk autoincr"`
	Name        string    `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Description string    `xorm:"TEXT"`
	Status      string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled'"`
	SortOrder   int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (requirementFollowupTypeV390) TableName() string { return "odm_requirement_followup_type" }

// AddODMRequirementFollowupFlow extends existing followups without rewriting
// historical rows. Empty snapshots explicitly mean "not captured historically".
func AddODMRequirementFollowupFlow(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(requirementFollowupV390), new(requirementFollowupTypeV390))
	return err
}
