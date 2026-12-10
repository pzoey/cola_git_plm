// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// isProjectTeamMember is a WRITE rule (T33 ORG-03): adding a lead followup
// and binding a product on a lead require membership of the opportunity team.
// It is not a read check; reads use CanReadData / DataScopeCond, so inherited
// or shared read access never widens these writes.
func isProjectTeamMember(ctx context.Context, doer *user_model.User, projectID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || projectID <= 0 {
		return false, nil
	}
	return db.GetEngine(ctx).
		Table("odm_project_team_member").
		Join("INNER", "odm_project_team", "odm_project_team.id = odm_project_team_member.project_team_id").
		Join("INNER", "odm_project", "odm_project.id = odm_project_team.project_id").
		Where("odm_project_team.project_id = ?", projectID).
		And("(odm_project.is_approved = ? OR odm_project.owner_id = ?)", true, doer.ID).
		And("odm_project_team_member.user_id = ?", doer.ID).
		Exist(&odm_model.ProjectTeamMember{})
}

// CanReadProject delegates to the unified data permission service, so the
// configured scope (management/team/department/all) decides visibility instead
// of a hardcoded team rule.
func CanReadProject(ctx context.Context, doer *user_model.User, projectID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || projectID <= 0 {
		return false, nil
	}
	return CanReadData(ctx, doer, "project", projectID)
}

func EnsureCanReadProject(ctx context.Context, doer *user_model.User, projectID int64) error {
	ok, err := CanReadProject(ctx, doer, projectID)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("无权访问该机会点")
	}
	return nil
}

// CanReadProjectTask checks task visibility without assuming an opportunity.
// Since T04 a task may hang only on a requirement or a lead (project_id = 0),
// so such tasks use the project_task data scope, which also covers requirement
// visibility. Tasks with an opportunity keep the project gate used by detail.
func CanReadProjectTask(ctx context.Context, doer *user_model.User, task *odm_model.ProjectTask) (bool, error) {
	if task == nil || doer == nil || doer.ID <= 0 {
		return false, nil
	}
	if task.ProjectID > 0 {
		return CanReadProject(ctx, doer, task.ProjectID)
	}
	return CanReadData(ctx, doer, "project_task", task.ID)
}

// EnsureCanReadProjectTask returns ErrDataScopeDenied for an invisible task,
// so callers can render 403/404 or degrade instead of a server error.
func EnsureCanReadProjectTask(ctx context.Context, doer *user_model.User, task *odm_model.ProjectTask) error {
	ok, err := CanReadProjectTask(ctx, doer, task)
	if err != nil {
		return err
	}
	if !ok {
		return ErrDataScopeDenied
	}
	return nil
}
