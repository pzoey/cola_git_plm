// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// ProjectTeamPerson is the team directory shown on the opportunity and in its
// action item picker. Unavailable accounts remain visible on the team tab.
type ProjectTeamPerson struct {
	ID              int64
	Name            string
	Login           string
	IsOwner         bool
	Available       bool
	UnfinishedTasks int64
}

func loadProjectTeam(ctx context.Context, projectID int64) (*odm_model.ProjectTeam, []odm_model.ProjectTeamMember, error) {
	team := new(odm_model.ProjectTeam)
	found, err := db.GetEngine(ctx).Where("project_id = ?", projectID).Get(team)
	if err != nil || !found {
		return nil, nil, err
	}
	var members []odm_model.ProjectTeamMember
	err = db.GetEngine(ctx).Where("project_team_id = ?", team.ID).Asc("id").Find(&members)
	return team, members, err
}

func addInitialProjectTeamMembers(ctx context.Context, projectID, ownerID int64, memberIDs []int64) error {
	if len(memberIDs) == 0 {
		return nil
	}
	team, _, err := loadProjectTeam(ctx, projectID)
	if err != nil {
		return err
	}
	if team == nil {
		return fmt.Errorf("机会点团队不存在")
	}
	for _, id := range memberIDs {
		if id != ownerID {
			if err := insertProjectTeamMember(ctx, team.ID, id); err != nil {
				return err
			}
		}
	}
	return nil
}

func insertProjectTeamMember(ctx context.Context, teamID, userID int64) error {
	_, err := db.GetEngine(ctx).Insert(&odm_model.ProjectTeamMember{
		ProjectTeamID: teamID, UserID: userID, TeamRole: projectTeamRoleMember, JoinedAt: time.Now(),
	})
	return err
}

func validateProjectTeamMemberIDs(ctx context.Context, ids []int64) ([]int64, error) {
	if len(ids) > 100 {
		return nil, fmt.Errorf("一次最多选择 100 位团队人员")
	}
	result := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			continue
		}
		if _, err := RequireActiveStaff(ctx, id, "团队人员"); err != nil {
			return nil, err
		}
		seen[id] = true
		result = append(result, id)
	}
	return result, nil
}

// ListProjectTeamPeople reads names only; callers must establish access to the
// opportunity (or its approval instance) before calling.
func ListProjectTeamPeople(ctx context.Context, project *odm_model.Project, withTaskCounts bool) ([]ProjectTeamPerson, error) {
	_, members, err := loadProjectTeam(ctx, project.ID)
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(members)+1)
	if project.OwnerID > 0 {
		ids = append(ids, project.OwnerID)
	}
	for _, member := range members {
		if member.UserID != project.OwnerID {
			ids = append(ids, member.UserID)
		}
	}
	result := make([]ProjectTeamPerson, 0, len(ids))
	for _, id := range ids {
		person := ProjectTeamPerson{ID: id, Name: fmt.Sprintf("用户 #%d", id), IsOwner: id == project.OwnerID}
		user, err := user_model.GetUserByID(ctx, id)
		if err != nil && !user_model.IsErrUserNotExist(err) {
			return nil, err
		}
		if err == nil && user != nil {
			person.Login = user.Name
			if person.Name = strings.TrimSpace(user.FullName); person.Name == "" {
				person.Name = user.Name
			}
			if user.IsIndividual() && user.IsActive && !user.ProhibitLogin {
				org, err := getUserOrg(ctx, id)
				if err != nil {
					return nil, err
				}
				person.Available = org.EmploymentStatus == orgActive
			}
		}
		if withTaskCounts && !person.IsOwner {
			person.UnfinishedTasks, err = countProjectTeamOpenTasks(ctx, project.ID, id)
			if err != nil {
				return nil, err
			}
		}
		result = append(result, person)
	}
	return result, nil
}

func countProjectTeamOpenTasks(ctx context.Context, projectID, userID int64) (int64, error) {
	// Resolve all three links for older tasks whose opportunity was not saved
	// directly on the task. This count never mutates an assignment.
	return db.GetEngine(ctx).
		Where("assignee_id = ?", userID).
		Where("(project_id = ? OR (project_id = 0 AND (lead_id IN (SELECT id FROM odm_lead WHERE project_id = ?) OR work_item_id IN (SELECT id FROM odm_work_item WHERE project_id = ?))))", projectID, projectID, projectID).
		In("task_status", odm_model.ProjectTaskStatusPlanned, odm_model.ProjectTaskStatusPending, odm_model.ProjectTaskStatusInProgress).
		Count(new(odm_model.ProjectTask))
}

func lockProjectTeamOpportunity(ctx context.Context, id int64) (*odm_model.Project, error) {
	if id <= 0 || !db.InTransaction(ctx) {
		return nil, fmt.Errorf("机会点团队操作缺少有效事务或所属机会点")
	}
	// A no-op update serializes membership changes and action selection on
	// the same opportunity on MySQL, PostgreSQL and SQLite.
	if _, err := db.GetEngine(ctx).ID(id).SetExpr("id", "id").NoAutoTime().Update(new(odm_model.Project)); err != nil {
		return nil, err
	}
	return odm_model.GetProjectByID(ctx, id)
}

type projectTeamHistoryFields struct {
	MemberIDs string `json:"team_member_ids"`
}

func projectTeamHistoryOf(members []odm_model.ProjectTeamMember) projectTeamHistoryFields {
	ids := make([]int64, 0, len(members))
	for _, member := range members {
		ids = append(ids, member.UserID)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	values := make([]string, 0, len(ids))
	for _, id := range ids {
		values = append(values, strconv.FormatInt(id, 10))
	}
	return projectTeamHistoryFields{MemberIDs: strings.Join(values, ",")}
}

// ChangeProjectTeamPeople applies a post-approval change immediately. Only
// the current owner may do this, including when the actor is an administrator.
func ChangeProjectTeamPeople(ctx context.Context, actor *user_model.User, projectID int64, addIDs []int64, removeID int64) (int64, error) {
	if actor == nil || actor.ID <= 0 || projectID <= 0 {
		return 0, fmt.Errorf("仅机会点负责人可维护团队")
	}
	var openTasks int64
	err := db.WithTx(ctx, func(ctx context.Context) error {
		project, err := lockProjectTeamOpportunity(ctx, projectID)
		if err != nil {
			return err
		}
		if project.OwnerID != actor.ID {
			return fmt.Errorf("仅机会点负责人可维护团队")
		}
		if !project.IsApproved {
			return fmt.Errorf("机会点审批通过后才可维护团队")
		}
		if err := EnsureBusinessWritable(ctx, "project", projectID); err != nil {
			return err
		}
		if removeID == project.OwnerID {
			return fmt.Errorf("不能移除机会点负责人")
		}
		team, members, err := loadProjectTeam(ctx, projectID)
		if err != nil {
			return err
		}
		if team == nil {
			return fmt.Errorf("机会点团队不存在")
		}
		before := projectTeamHistoryOf(members)
		switch {
		case removeID > 0:
			openTasks, err = countProjectTeamOpenTasks(ctx, projectID, removeID)
			if err != nil {
				return err
			}
			if _, err := db.GetEngine(ctx).Where("project_team_id = ? AND user_id = ?", team.ID, removeID).Delete(new(odm_model.ProjectTeamMember)); err != nil {
				return err
			}
		case len(addIDs) > 0:
			ids, err := validateProjectTeamMemberIDs(ctx, addIDs)
			if err != nil {
				return err
			}
			present := map[int64]bool{project.OwnerID: true}
			for _, member := range members {
				present[member.UserID] = true
			}
			for _, id := range ids {
				if !present[id] {
					if err := insertProjectTeamMember(ctx, team.ID, id); err != nil {
						return err
					}
				}
			}
		default:
			return fmt.Errorf("请选择团队人员")
		}
		_, updated, err := loadProjectTeam(ctx, projectID)
		if err != nil {
			return err
		}
		return RecordBusinessChange(ctx, BusinessChangeRequest{
			BusinessType: "project", BusinessID: projectID, Operation: odm_model.BusinessChangeUpdate,
			Operator: actor, TraceID: NewApprovalTraceID(), Before: before, After: projectTeamHistoryOf(updated),
		})
	})
	if err == nil {
		SyncOpportunityProductGitAccess(ctx, projectID)
	}
	return openTasks, err
}
