// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// Project team roles. The owner is the only「leader」; everyone else in the
// team, a kept previous owner included, is a「member」.
const (
	projectTeamRoleLeader = "leader"
	projectTeamRoleMember = "member"
)

// staffSearchPageSize is shared by the paged modal and the legacy search.
const staffSearchPageSize = 20

// StaffSearchItem is one person offered by the owner change dialog. It only
// carries what the picker shows; mail addresses and account details stay out.
type StaffSearchItem struct {
	ID             int64    `json:"id"`
	Name           string   `json:"name"`
	FullName       string   `json:"full_name"`
	DepartmentName string   `json:"department_name"`
	Roles          []string `json:"roles"`
}

type StaffSearchPage struct {
	Items    []*StaffSearchItem `json:"items"`
	Page     int                `json:"page"`
	PageSize int                `json:"page_size"`
	Total    int64              `json:"total"`
}

// SearchActiveStaff keeps the simple first-page search for existing callers.
func SearchActiveStaff(ctx context.Context, keyword string, departmentID int64) ([]*StaffSearchItem, error) {
	result, err := SearchActiveStaffPage(ctx, keyword, departmentID, 1)
	if err != nil {
		return nil, err
	}
	return result.Items, nil
}

// SearchActiveStaffPage offers only employed, active, sign-in enabled people.
// Keep internal account details and contact information out of picker results.
func SearchActiveStaffPage(ctx context.Context, keyword string, departmentID int64, pageNumber int) (*StaffSearchPage, error) {
	return searchActiveStaffPage(ctx, keyword, departmentID, pageNumber, nil)
}

// StaffPickerDetails enriches a page of already scoped choices with directory labels.
func StaffPickerDetails(ctx context.Context, userIDs []int64) (*StaffSearchPage, error) {
	if len(userIDs) == 0 || len(userIDs) > staffSearchPageSize {
		return nil, fmt.Errorf("请选择1至%d位人员", staffSearchPageSize)
	}
	return searchActiveStaffPage(ctx, "", 0, 1, userIDs)
}

func searchActiveStaffPage(ctx context.Context, keyword string, departmentID int64, pageNumber int, userIDs []int64) (*StaffSearchPage, error) {
	page, err := ListOrganizationPeople(ctx, OrganizationPeopleOptions{
		CandidatesOnly: true,
		UserIDs:        userIDs,
		Keyword:        strings.TrimSpace(keyword),
		DepartmentID:   departmentID,
		Page:           pageNumber,
		Limit:          staffSearchPageSize,
	})
	if err != nil {
		return nil, err
	}
	ids := make([]int64, 0, len(page.Items))
	for _, person := range page.Items {
		ids = append(ids, person.ID)
	}
	rolesByUser, err := odm_model.ListRolesByUserIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	items := make([]*StaffSearchItem, 0, len(page.Items))
	for _, person := range page.Items {
		item := &StaffSearchItem{ID: person.ID, Name: person.Name, FullName: person.FullName, DepartmentName: person.DepartmentName}
		for _, role := range rolesByUser[person.ID] {
			if role.Enabled {
				item.Roles = append(item.Roles, role.Name)
			}
		}
		items = append(items, item)
	}
	return &StaffSearchPage{Items: items, Page: page.Page, PageSize: page.Limit, Total: page.Total}, nil
}

// RequireActiveStaff checks that a new owner or assignee is an individual
// account that is active, allowed to sign in and not marked as resigned.
// role names the field in the error, for example「负责人」or「处理人」.
func RequireActiveStaff(ctx context.Context, userID int64, role string) (*user_model.User, error) {
	if userID <= 0 {
		return nil, fmt.Errorf("请选择%s", role)
	}
	user, err := user_model.GetUserByID(ctx, userID)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return nil, fmt.Errorf("所选%s不存在", role)
		}
		return nil, err
	}
	if !user.IsIndividual() || !user.IsActive || user.ProhibitLogin {
		return nil, fmt.Errorf("所选%s账号不可用，请选择在职且可登录的人员", role)
	}
	row, err := getUserOrg(ctx, userID)
	if err != nil {
		return nil, err
	}
	if row.EmploymentStatus != orgActive {
		return nil, fmt.Errorf("所选%s已离职，请选择在职人员", role)
	}
	return user, nil
}

// ChangeCustomerOwner hands one customer to a new owner from the owner change
// dialog. keepOldInTeam keeps the previous owner as a customer team member;
// without it the previous owner leaves the customer team. The route checks
// odm:customer:owner-change; the data permission is checked here. A disabled
// customer is history and keeps its owner (ownership_transfer.go).
func ChangeCustomerOwner(ctx context.Context, actor *user_model.User, customerID, ownerID int64, keepOldInTeam bool) error {
	if err := ensureCanChangeCustomerOwner(ctx, actor, customerID); err != nil {
		return err
	}
	if _, err := RequireActiveStaff(ctx, ownerID, "负责人"); err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		customer, err := odm_model.GetCustomerByIDForUpdate(ctx, customerID)
		if err != nil {
			return err
		}
		if err := requireUnfinished(ctx, "odm_customer", customer.ID, unfinishedOwnershipConds.Customer, finishedCustomerOwnerMessage); err != nil {
			return err
		}
		previous := customer.OwnerID
		if previous == ownerID {
			return nil
		}
		if _, err := db.GetEngine(ctx).ID(customerID).Cols("owner_id").Update(&odm_model.Customer{OwnerID: ownerID}); err != nil {
			return err
		}
		return syncCustomerPreviousOwner(ctx, customerID, previous, keepOldInTeam)
	})
}

// syncCustomerPreviousOwner keeps or removes the previous owner in the
// customer team after an owner change.
func syncCustomerPreviousOwner(ctx context.Context, customerID, previous int64, keep bool) error {
	if previous <= 0 {
		return nil
	}
	exists, err := odm_model.HasCustomerTeamMember(ctx, customerID, previous)
	if err != nil {
		return err
	}
	switch {
	case keep && !exists:
		_, err = db.GetEngine(ctx).Insert(&odm_model.CustomerTeamMember{CustomerID: customerID, UserID: previous})
	case !keep && exists:
		_, err = db.GetEngine(ctx).Where("customer_id = ? AND user_id = ?", customerID, previous).Delete(new(odm_model.CustomerTeamMember))
	}
	return err
}

// ChangeProjectOwner hands one opportunity to a new owner from the owner
// change dialog. The new owner becomes the only team leader; the previous
// owner stays in the team as a member when keepOldInTeam is set and leaves the
// team otherwise. The route checks odm:project:owner-change. A finished
// opportunity keeps its owner (ownership_transfer.go).
func ChangeProjectOwner(ctx context.Context, doer *user_model.User, projectID, ownerID int64, keepOldInTeam bool) error {
	if err := EnsureBusinessWritable(ctx, "project", projectID); err != nil {
		return err
	}
	if err := EnsureCanReadProject(ctx, doer, projectID); err != nil {
		return err
	}
	if _, err := RequireActiveStaff(ctx, ownerID, "负责人"); err != nil {
		return err
	}
	err := db.WithTx(ctx, func(ctx context.Context) error {
		project, err := lockProjectTeamOpportunity(ctx, projectID)
		if err != nil {
			return err
		}
		if err := requireUnfinished(ctx, "odm_project", project.ID, unfinishedOwnershipConds.Project, finishedProjectOwnerMessage); err != nil {
			return err
		}
		previous := project.OwnerID
		if previous != ownerID {
			if _, err := db.GetEngine(ctx).ID(projectID).Cols("owner_id").Update(&odm_model.Project{OwnerID: ownerID}); err != nil {
				return err
			}
		}
		return syncProjectTeamOwner(ctx, projectID, previous, ownerID, keepOldInTeam)
	})
	if err == nil {
		SyncOpportunityProductGitAccess(ctx, projectID)
	}
	return err
}

// syncProjectTeamOwner makes the team of an opportunity agree with its owner:
// team_leader_id points at the owner, the owner's member row has the leader
// role and no other member keeps the leader role. The previous owner is turned
// into a member when keepPrevious is set and removed from the team otherwise.
// Earlier owner changes only added the new leader and left the old leader
// row as「leader」; this also repairs those rows.
func syncProjectTeamOwner(ctx context.Context, projectID, previous, ownerID int64, keepPrevious bool) error {
	team := new(odm_model.ProjectTeam)
	has, err := db.GetEngine(ctx).Where("project_id = ?", projectID).Get(team)
	if err != nil {
		return err
	}
	if !has {
		return fmt.Errorf("机会点团队不存在，无法同步负责人")
	}
	members := make([]*odm_model.ProjectTeamMember, 0, 8)
	if err := db.GetEngine(ctx).Where("project_team_id = ?", team.ID).Find(&members); err != nil {
		return err
	}
	ownerFound := false
	for _, member := range members {
		switch {
		case member.UserID == ownerID:
			ownerFound = true
			if member.TeamRole != projectTeamRoleLeader {
				if _, err := db.GetEngine(ctx).ID(member.ID).Cols("team_role").Update(&odm_model.ProjectTeamMember{TeamRole: projectTeamRoleLeader}); err != nil {
					return err
				}
			}
		case member.UserID == previous && previous != ownerID && !keepPrevious:
			if _, err := db.GetEngine(ctx).ID(member.ID).Delete(new(odm_model.ProjectTeamMember)); err != nil {
				return err
			}
		case member.TeamRole == projectTeamRoleLeader:
			if _, err := db.GetEngine(ctx).ID(member.ID).Cols("team_role").Update(&odm_model.ProjectTeamMember{TeamRole: projectTeamRoleMember}); err != nil {
				return err
			}
		}
	}
	if !ownerFound {
		if _, err := db.GetEngine(ctx).Insert(&odm_model.ProjectTeamMember{ProjectTeamID: team.ID, UserID: ownerID, TeamRole: projectTeamRoleLeader, JoinedAt: time.Now()}); err != nil {
			return err
		}
	}
	if previous > 0 && previous != ownerID && keepPrevious {
		found := false
		for _, member := range members {
			if member.UserID == previous {
				found = true
				break
			}
		}
		if !found {
			if _, err := db.GetEngine(ctx).Insert(&odm_model.ProjectTeamMember{ProjectTeamID: team.ID, UserID: previous, TeamRole: projectTeamRoleMember, JoinedAt: time.Now()}); err != nil {
				return err
			}
		}
	}
	if team.TeamLeaderID != ownerID {
		if _, err := db.GetEngine(ctx).ID(team.ID).Cols("team_leader_id").Update(&odm_model.ProjectTeam{TeamLeaderID: ownerID}); err != nil {
			return err
		}
	}
	return nil
}
