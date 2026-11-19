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

// CanReadProject uses current project-team membership as the sole business
// visibility grant. Neither creator, owner nor system-admin status bypasses it.
func CanReadProject(ctx context.Context, doer *user_model.User, projectID int64) (bool, error) {
 if doer == nil || doer.ID <= 0 || projectID <= 0 { return false, nil }
 var count int64
 var err error
 count, err = db.GetEngine(ctx).Table("odm_project_team_member").
  Join("INNER", "odm_project_team", "odm_project_team.id = odm_project_team_member.project_team_id").
  Where("odm_project_team.project_id = ? AND odm_project_team_member.user_id = ?", projectID, doer.ID).Count()
 return count > 0, err
}

func EnsureCanReadProject(ctx context.Context, doer *user_model.User, projectID int64) error {
 ok, err := CanReadProject(ctx, doer, projectID)
 if err != nil { return err }
 if !ok { return fmt.Errorf("无权访问该项目") }
 return nil
}
