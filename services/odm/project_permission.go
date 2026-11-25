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

// projectTeamCanRead is the team-level primitive kept for the registered
// "project_team" resolver. The resolver must not call CanReadProject, because
// CanReadProject already goes through the configured scope and would recurse.
func projectTeamCanRead(ctx context.Context, doer *user_model.User, projectID int64) (bool, error) {
	if doer == nil || doer.ID <= 0 || projectID <= 0 {
		return false, nil
	}
	return db.GetEngine(ctx).
		Table("odm_project_team_member").
		Join("INNER", "odm_project_team", "odm_project_team.id = odm_project_team_member.project_team_id").
		Where("odm_project_team.project_id = ?", projectID).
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
