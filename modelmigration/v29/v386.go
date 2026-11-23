// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type taskFieldsV386 struct {
	Description        string    `xorm:"TEXT"`
	WorkGoal           string    `xorm:"TEXT"`
	AcceptanceCriteria string    `xorm:"TEXT"`
	ResultText         string    `xorm:"TEXT"`
	StartedAt          time.Time `xorm:"DATETIME"`
}

func (taskFieldsV386) TableName() string { return "odm_project_task" }

type projectFieldsV386 struct {
	ProjectTypeID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
}

func (projectFieldsV386) TableName() string { return "odm_project" }

type projectTypeV386 struct {
	ID        int64     `xorm:"pk autoincr"`
	Name      string    `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Status    string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled'"`
	SortOrder int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (projectTypeV386) TableName() string { return "odm_project_type" }

// AddODMCoreBusinessFields adds only missing columns, preserving legacy data.
func AddODMCoreBusinessFields(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(taskFieldsV386), new(projectFieldsV386), new(projectTypeV386))
	return err
}
