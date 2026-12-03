// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"strconv"
	"strings"

	user_model "gitea.dev/models/user"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func formProjectTeamIDs(ctx *context.Context) []int64 {
	values := formStringValues(ctx, "team_member_ids")
	ids := make([]int64, 0, len(values))
	for _, value := range values {
		id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			return []int64{0} // rejected by the same service validation as an unknown user
		}
		ids = append(ids, id)
	}
	return ids
}

func projectTeamPreselected(ctx *context.Context, ids []int64) []odm_service.StaffSearchItem {
	selected := make([]odm_service.StaffSearchItem, 0, min(100, len(ids)))
	seen := make(map[int64]bool)
	for _, id := range ids[:min(100, len(ids))] {
		if id <= 0 || seen[id] {
			continue
		}
		seen[id] = true
		if u, err := user_model.GetUserByID(ctx, id); err == nil && u.IsIndividual() && u.IsActive && !u.ProhibitLogin {
			selected = append(selected, odm_service.StaffSearchItem{ID: u.ID, Name: u.Name, FullName: u.FullName})
		}
	}
	return selected
}

// ProjectTeamPeopleAdd saves the multiple person selection of the owner.
func ProjectTeamPeopleAdd(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if !requireProjectMembership(ctx, id) {
		return
	}
	if _, err := odm_service.ChangeProjectTeamPeople(ctx, ctx.Doer, id, formProjectTeamIDs(ctx), 0); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("团队人员已更新")
	}
	projectRedirect(ctx, id, odm_service.ProjectDetailTabTeam)
}

// ProjectTeamPersonRemove leaves the person's existing action items and tasks
// assigned as before. The response reiterates a handover warning when needed.
func ProjectTeamPersonRemove(ctx *context.Context) {
	id, memberID := ctx.PathParamInt64("id"), ctx.PathParamInt64("userID")
	if !requireProjectMembership(ctx, id) {
		return
	}
	open, err := odm_service.ChangeProjectTeamPeople(ctx, ctx.Doer, id, nil, memberID)
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else if open > 0 {
		ctx.Flash.Success(fmt.Sprintf("已移出该团队人员。其 %d 项未完成的工作任务未改派，请安排交接。", open))
	} else {
		ctx.Flash.Success("已移出该团队人员")
	}
	projectRedirect(ctx, id, odm_service.ProjectDetailTabTeam)
}
