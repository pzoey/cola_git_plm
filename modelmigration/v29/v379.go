// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
)

type odmProjectLifecycleV379 struct {
	ID             int64     `xorm:"pk autoincr"`
	ProjectStage   string    `xorm:"VARCHAR(30) NOT NULL DEFAULT 'demand' INDEX"`
	ProjectState   string    `xorm:"VARCHAR(30) NOT NULL DEFAULT 'active' INDEX"`
	StageUpdatedAt time.Time `xorm:"DATETIME"`
}
func (odmProjectLifecycleV379) TableName() string { return "odm_project" }

type odmProjectLifecycleLogV379 struct {
	ID        int64     `xorm:"pk autoincr"`
	ProjectID int64     `xorm:"NOT NULL INDEX"`
	FromStage string    `xorm:"VARCHAR(30)"`
	ToStage   string    `xorm:"VARCHAR(30)"`
	FromState string    `xorm:"VARCHAR(30)"`
	ToState   string    `xorm:"VARCHAR(30)"`
	Note      string    `xorm:"TEXT"`
	ActorID   int64     `xorm:"NOT NULL INDEX"`
	CreatedAt time.Time `xorm:"created INDEX"`
}
func (odmProjectLifecycleLogV379) TableName() string { return "odm_project_lifecycle_log" }

func AddODMProjectLifecycle(_ context.Context, x base.EngineMigration) error {
	if err := x.Sync(new(odmProjectLifecycleV379), new(odmProjectLifecycleLogV379)); err != nil { return err }
	// Preserve historical project status while assigning a sensible initial business stage.
	if _, err := x.Exec("UPDATE odm_project SET project_stage = CASE WHEN project_status = 'completed' THEN 'closed' WHEN project_status = 'in_progress' THEN 'prototyping' ELSE 'demand' END WHERE project_stage = '' OR project_stage IS NULL"); err != nil { return err }
	if _, err := x.Exec("UPDATE odm_project SET project_state = CASE WHEN project_status = 'cancelled' THEN 'terminated' ELSE 'active' END WHERE project_state = '' OR project_state IS NULL"); err != nil { return err }
	return nil
}
