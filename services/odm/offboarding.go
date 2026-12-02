// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/optional"
	"gitea.dev/modules/util"
	user_service "gitea.dev/services/user"

	"xorm.io/builder"
)

// Resignation handover (离职交接). One person leaves: their account is marked
// resigned and can no longer sign in, and the business records they own or
// maintain are handed to one successor in a single transaction. The account is
// not deleted and is_active is not changed, so history keeps showing the name.
//
// Handed over (offboardingItems): customer owner, customer team membership,
// lead owner, opportunity owner and team membership, work item owner, open
// task assignee, product team membership, department leader, direct reports
// and material category owner. Not handed over: open approval tasks (only
// listed, the flow keeps its assignee), fixed users in task templates,
// creator fields and personal engineering workspaces.

// invalidOffboarding is a handover the operator has to correct. The message
// is shown as is; errors.Is(err, util.ErrInvalidArgument) holds.
func invalidOffboarding(format string, args ...any) error {
	return util.NewInvalidArgumentErrorf(format, args...)
}

// offboardingReasonMax caps the reason of a cross department successor.
const offboardingReasonMax = 500

// openTaskStatuses are the task states still waiting for their assignee.
var openTaskStatuses = []string{odm_model.ProjectTaskStatusPlanned, odm_model.ProjectTaskStatusPending, odm_model.ProjectTaskStatusInProgress}

// OffboardingItem is one kind of record and how many rows are handed over.
type OffboardingItem struct {
	Code  string `json:"code"`
	Label string `json:"label"`
	Count int64  `json:"count"`
}

// OffboardingApproval is one open approval task of the person. It is listed
// for the operator and never transferred.
type OffboardingApproval struct {
	TaskID        int64  `json:"task_id"`
	InstanceID    int64  `json:"instance_id"`
	BusinessType  string `json:"business_type"`
	BusinessTitle string `json:"business_title"`
	StepName      string `json:"step_name"`
}

// OffboardingPreview is what the handover form shows before confirming.
type OffboardingPreview struct {
	UserID           int64                  `json:"user_id"`
	Name             string                 `json:"name"`
	FullName         string                 `json:"full_name"`
	DepartmentID     int64                  `json:"department_id"`
	DepartmentName   string                 `json:"department_name"`
	Resigned         bool                   `json:"resigned"`
	Candidates       []*StaffSearchItem     `json:"candidates"`
	Items            []*OffboardingItem     `json:"items"`
	PendingApprovals []*OffboardingApproval `json:"pending_approvals"`
}

// OffboardingInput is the confirmed handover form.
type OffboardingInput struct {
	SuccessorID     int64  `json:"successor_id"`
	CrossDepartment bool   `json:"cross_department"`
	Reason          string `json:"reason"`
}

// OffboardingResult reports a finished handover.
type OffboardingResult struct {
	RecordID         int64                  `json:"record_id"`
	Items            []*OffboardingItem     `json:"items"`
	PendingApprovals []*OffboardingApproval `json:"pending_approvals"`
}

type offboardingItemDef struct {
	Code  string
	Label string
	count func(ctx context.Context, userID int64) (int64, error)
}

// offboardingItems lists the handover items in the order the form shows them.
func offboardingItems() []offboardingItemDef {
	by := func(bean any, column string, extra ...builder.Cond) func(ctx context.Context, userID int64) (int64, error) {
		return func(ctx context.Context, userID int64) (int64, error) {
			cond := builder.Cond(builder.Eq{column: userID})
			for _, c := range extra {
				cond = cond.And(c)
			}
			return db.GetEngine(ctx).Where(cond).Count(bean)
		}
	}
	return []offboardingItemDef{
		{"customer_owner", "客户负责人", by(new(odm_model.Customer), "owner_id")},
		{"customer_team", "客户团队成员", by(new(odm_model.CustomerTeamMember), "user_id")},
		{"lead_owner", "线索负责人", by(new(odm_model.Lead), "owner_id")},
		{"project_owner", "机会点负责人", by(new(odm_model.Project), "owner_id")},
		{"project_team", "机会点团队成员", by(new(odm_model.ProjectTeamMember), "user_id")},
		{"work_item_owner", "工作事项负责人", by(new(odm_model.ProjectRequirement), "owner_id")},
		{"task_assignee", "未完成工作任务处理人", by(new(odm_model.ProjectTask), "assignee_id", builder.In("task_status", openTaskStatuses))},
		{"product_team", "产品团队成员", by(new(odm_model.ProductTeamMember), "user_id")},
		{"department_leader", "部门负责人", by(new(odm_model.Department), "leader_user_id")},
		{"direct_report", "直属下属（直属上级改为继承人）", by(new(odm_model.UserOrg), "supervisor_user_id")},
		{"category_material_owner", "物料分类负责人", by(new(odm_model.Category), "material_owner_id")},
	}
}

func countOffboardingItems(ctx context.Context, userID int64) ([]*OffboardingItem, error) {
	defs := offboardingItems()
	items := make([]*OffboardingItem, 0, len(defs))
	for _, def := range defs {
		count, err := def.count(ctx, userID)
		if err != nil {
			return nil, err
		}
		items = append(items, &OffboardingItem{Code: def.Code, Label: def.Label, Count: count})
	}
	return items, nil
}

func listPendingApprovals(ctx context.Context, userID int64) ([]*OffboardingApproval, error) {
	tasks := make([]*odm_model.ApprovalTask, 0, 8)
	if err := db.GetEngine(ctx).Where("assignee_id = ? AND status = ?", userID, odm_model.ApprovalTaskStatusPending).
		Asc("id").Find(&tasks); err != nil {
		return nil, err
	}
	result := make([]*OffboardingApproval, 0, len(tasks))
	for _, task := range tasks {
		item := &OffboardingApproval{TaskID: task.ID, InstanceID: task.InstanceID, StepName: task.StepName}
		instance := new(odm_model.ApprovalInstance)
		if has, err := db.GetEngine(ctx).ID(task.InstanceID).Get(instance); err != nil {
			return nil, err
		} else if has {
			item.BusinessType, item.BusinessTitle = instance.BusinessType, instance.BusinessTitle
		}
		result = append(result, item)
	}
	return result, nil
}

// sameDepartmentCandidates lists the active, sign-in allowed people of the
// primary department of the leaving person, without sub-departments.
func sameDepartmentCandidates(ctx context.Context, userID, departmentID int64) ([]*StaffSearchItem, error) {
	if departmentID <= 0 {
		return []*StaffSearchItem{}, nil
	}
	page, err := ListOrganizationPeople(ctx, OrganizationPeopleOptions{CandidatesOnly: true, DepartmentID: departmentID, Limit: 100})
	if err != nil {
		return nil, err
	}
	items := make([]*StaffSearchItem, 0, len(page.Items))
	for _, person := range page.Items {
		if person.ID == userID {
			continue
		}
		items = append(items, &StaffSearchItem{ID: person.ID, Name: person.Name, FullName: person.FullName, DepartmentName: person.DepartmentName})
	}
	return items, nil
}

// PreviewOffboarding returns the handover form data of one person: the same
// department successors, the number of records per item and the open
// approval tasks that stay where they are.
func PreviewOffboarding(ctx context.Context, userID int64) (*OffboardingPreview, error) {
	user, err := organizationUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	row, err := getUserOrg(ctx, userID)
	if err != nil {
		return nil, err
	}
	preview := &OffboardingPreview{UserID: user.ID, Name: user.Name, FullName: user.FullName,
		DepartmentID: row.DepartmentID, Resigned: row.EmploymentStatus == orgResigned}
	if row.DepartmentID > 0 {
		if department, err := GetDepartment(ctx, row.DepartmentID); err == nil {
			preview.DepartmentName = department.Name
		}
	}
	if preview.Candidates, err = sameDepartmentCandidates(ctx, userID, row.DepartmentID); err != nil {
		return nil, err
	}
	if preview.Items, err = countOffboardingItems(ctx, userID); err != nil {
		return nil, err
	}
	if preview.PendingApprovals, err = listPendingApprovals(ctx, userID); err != nil {
		return nil, err
	}
	return preview, nil
}

// offboardingTaskChange is one task handed over, notified after commit.
type offboardingTaskChange struct {
	Task           *odm_model.ProjectTask
	PreviousID     int64
	PreviousStatus string
}

// ResignPerson marks one person resigned and hands their records to the
// successor. Everything is written in one transaction; the task notices and
// the product team Gitea sync run after the commit. The route checks
// odm:admin_users:resign.
func ResignPerson(ctx context.Context, actor *user_model.User, userID int64, input OffboardingInput) (*OffboardingResult, error) {
	if actor == nil || actor.ID <= 0 {
		return nil, invalidOffboarding("请先登录")
	}
	if userID == actor.ID {
		return nil, invalidOffboarding("不能为自己办理离职")
	}
	if input.SuccessorID == userID {
		return nil, invalidOffboarding("继承人不能是离职人员本人")
	}
	input.Reason = strings.TrimSpace(input.Reason)
	if utf8.RuneCountInString(input.Reason) > offboardingReasonMax {
		return nil, invalidOffboarding("原因不超过 %d 字", offboardingReasonMax)
	}
	user, err := organizationUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if user.IsAdmin && !actor.IsAdmin {
		return nil, invalidOffboarding("系统管理员只能由系统管理员办理离职")
	}
	successor, err := RequireActiveStaff(ctx, input.SuccessorID, "继承人")
	if err != nil {
		return nil, invalidOffboarding("%s", err.Error())
	}
	leaving, err := getUserOrg(ctx, userID)
	if err != nil {
		return nil, err
	}
	if leaving.EmploymentStatus == orgResigned {
		return nil, invalidOffboarding("该人员已办理离职")
	}
	successorOrg, err := getUserOrg(ctx, successor.ID)
	if err != nil {
		return nil, err
	}
	if input.CrossDepartment {
		if input.Reason == "" {
			return nil, invalidOffboarding("改选其他部门的继承人时须填写原因")
		}
	} else {
		candidates, err := sameDepartmentCandidates(ctx, userID, leaving.DepartmentID)
		if err != nil {
			return nil, err
		}
		found := false
		for _, candidate := range candidates {
			found = found || candidate.ID == successor.ID
		}
		if !found {
			return nil, invalidOffboarding("继承人须为同一主部门的在职人员；如需选择其他部门人员，请勾选「改选其他部门」并填写原因")
		}
	}
	if user.IsAdmin && user.IsActive && !user.ProhibitLogin {
		available, err := db.GetEngine(ctx).Where("id <> ? AND type = ? AND is_admin = ? AND is_active = ? AND prohibit_login = ?",
			userID, user_model.UserTypeIndividual, true, true, false).Exist(new(user_model.User))
		if err != nil {
			return nil, err
		}
		if !available {
			return nil, invalidOffboarding("不能为最后一名可登录的系统管理员办理离职")
		}
	}

	result := &OffboardingResult{}
	var taskChanges []*offboardingTaskChange
	productTeams := map[int64]bool{}
	err = withOrganizationWrite(ctx, func(ctx context.Context) error {
		items, err := countOffboardingItems(ctx, userID)
		if err != nil {
			return err
		}
		approvals, err := listPendingApprovals(ctx, userID)
		if err != nil {
			return err
		}
		result.Items, result.PendingApprovals = items, approvals
		if taskChanges, err = handOverRecords(ctx, userID, successor.ID, leaving, productTeams); err != nil {
			return err
		}
		resigned := orgResigned
		if err := savePersonOrganization(ctx, userID, OrganizationPersonInput{EmploymentStatus: &resigned}); err != nil {
			return err
		}
		if !user.ProhibitLogin {
			if err := user_service.UpdateAuth(ctx, user, &user_service.UpdateAuthOptions{ProhibitLogin: optional.Some(true)}); err != nil {
				return organizationAccountError(err)
			}
		}
		summary := make(map[string]int64, len(items))
		for _, item := range items {
			summary[item.Code] = item.Count
		}
		summaryJSON, err := json.Marshal(summary)
		if err != nil {
			return err
		}
		approvalJSON, err := json.Marshal(approvals)
		if err != nil {
			return err
		}
		record := &odm_model.OffboardingRecord{
			UserID: userID, DepartmentID: leaving.DepartmentID,
			SuccessorID: successor.ID, SuccessorDepartmentID: successorOrg.DepartmentID,
			CrossDepartment: input.CrossDepartment, Reason: input.Reason,
			Summary: string(summaryJSON), PendingApprovals: string(approvalJSON), OperatorID: actor.ID,
		}
		if err := db.Insert(ctx, record); err != nil {
			return err
		}
		result.RecordID = record.ID
		return nil
	})
	if err != nil {
		return nil, err
	}

	// After commit: notices and the Gitea team sync never undo the handover.
	for _, change := range taskChanges {
		notifyOffboardedProjectTask(ctx, actor, change)
	}
	for teamID := range productTeams {
		if err := SyncProductTeam(ctx, teamID); err != nil {
			log.Warn("Offboarding product team %d sync failed: %v", teamID, err)
		}
	}
	return result, nil
}

// handOverRecords moves every handover item from userID to successorID inside
// the caller's transaction and returns the tasks whose assignee changed.
func handOverRecords(ctx context.Context, userID, successorID int64, leaving *odm_model.UserOrg, productTeams map[int64]bool) ([]*offboardingTaskChange, error) {
	e := db.GetEngine(ctx)
	move := func(bean any, column string) error {
		_, err := e.Table(bean).Where(builder.Eq{column: userID}).Update(map[string]any{column: successorID})
		return err
	}

	// Customer owner and customer team.
	if err := move(new(odm_model.Customer), "owner_id"); err != nil {
		return nil, err
	}
	customerRows := make([]*odm_model.CustomerTeamMember, 0, 8)
	if err := e.Where("user_id = ?", userID).Find(&customerRows); err != nil {
		return nil, err
	}
	for _, row := range customerRows {
		exists, err := odm_model.HasCustomerTeamMember(ctx, row.CustomerID, successorID)
		if err != nil {
			return nil, err
		}
		if exists {
			_, err = e.ID(row.ID).Delete(new(odm_model.CustomerTeamMember))
		} else {
			_, err = e.ID(row.ID).Cols("user_id").Update(&odm_model.CustomerTeamMember{UserID: successorID})
		}
		if err != nil {
			return nil, err
		}
	}

	// Lead owner.
	if err := move(new(odm_model.Lead), "owner_id"); err != nil {
		return nil, err
	}

	// Opportunity owner: the successor becomes the team leader and the
	// leaving person leaves the team. Other teams: the successor takes the
	// leaving person's place and role.
	projects := make([]*odm_model.Project, 0, 8)
	if err := e.Where("owner_id = ?", userID).Find(&projects); err != nil {
		return nil, err
	}
	for _, project := range projects {
		if _, err := e.ID(project.ID).Cols("owner_id").Update(&odm_model.Project{OwnerID: successorID}); err != nil {
			return nil, err
		}
		if err := syncProjectTeamOwner(ctx, project.ID, userID, successorID, false); err != nil {
			return nil, err
		}
	}
	projectRows := make([]*odm_model.ProjectTeamMember, 0, 8)
	if err := e.Where("user_id = ?", userID).Find(&projectRows); err != nil {
		return nil, err
	}
	for _, row := range projectRows {
		existing := new(odm_model.ProjectTeamMember)
		has, err := e.Where("project_team_id = ? AND user_id = ?", row.ProjectTeamID, successorID).Get(existing)
		if err != nil {
			return nil, err
		}
		if has {
			if row.TeamRole == projectTeamRoleLeader && existing.TeamRole != projectTeamRoleLeader {
				if _, err := e.ID(existing.ID).Cols("team_role").Update(&odm_model.ProjectTeamMember{TeamRole: projectTeamRoleLeader}); err != nil {
					return nil, err
				}
			}
			_, err = e.ID(row.ID).Delete(new(odm_model.ProjectTeamMember))
		} else {
			_, err = e.ID(row.ID).Cols("user_id").Update(&odm_model.ProjectTeamMember{UserID: successorID})
		}
		if err != nil {
			return nil, err
		}
	}
	if err := move(new(odm_model.ProjectTeam), "team_leader_id"); err != nil {
		return nil, err
	}

	// Work item owner.
	if err := move(new(odm_model.ProjectRequirement), "owner_id"); err != nil {
		return nil, err
	}

	// Open tasks: assignee only, notified after commit.
	tasks := make([]*odm_model.ProjectTask, 0, 16)
	if err := e.Where("assignee_id = ?", userID).In("task_status", openTaskStatuses).Find(&tasks); err != nil {
		return nil, err
	}
	changes := make([]*offboardingTaskChange, 0, len(tasks))
	for _, task := range tasks {
		change := &offboardingTaskChange{Task: task, PreviousID: task.AssigneeID, PreviousStatus: task.TaskStatus}
		task.AssigneeID = successorID
		task.UpdatedAt = time.Now()
		if _, err := e.ID(task.ID).Cols("assignee_id", "updated_at").Update(task); err != nil {
			return nil, err
		}
		changes = append(changes, change)
	}

	// Product teams: same place and role, then a new Gitea sync target.
	productRows := make([]*odm_model.ProductTeamMember, 0, 8)
	if err := e.Where("user_id = ?", userID).Find(&productRows); err != nil {
		return nil, err
	}
	for _, row := range productRows {
		existing := new(odm_model.ProductTeamMember)
		has, err := e.Where("product_team_id = ? AND user_id = ?", row.ProductTeamID, successorID).Get(existing)
		if err != nil {
			return nil, err
		}
		if has {
			if row.TeamRole == odm_model.ProductTeamRoleLeader && existing.TeamRole != odm_model.ProductTeamRoleLeader {
				if _, err := e.ID(existing.ID).Cols("team_role").Update(&odm_model.ProductTeamMember{TeamRole: odm_model.ProductTeamRoleLeader}); err != nil {
					return nil, err
				}
			}
			_, err = e.ID(row.ID).Delete(new(odm_model.ProductTeamMember))
		} else {
			_, err = e.ID(row.ID).Cols("user_id").Update(&odm_model.ProductTeamMember{UserID: successorID})
		}
		if err != nil {
			return nil, err
		}
		productTeams[row.ProductTeamID] = true
	}
	leaderTeams := make([]*odm_model.ProductTeam, 0, 4)
	if err := e.Where("team_leader_id = ?", userID).Find(&leaderTeams); err != nil {
		return nil, err
	}
	for _, team := range leaderTeams {
		if _, err := e.ID(team.ID).Cols("team_leader_id").Update(&odm_model.ProductTeam{TeamLeaderID: successorID}); err != nil {
			return nil, err
		}
		productTeams[team.ID] = true
	}
	for teamID := range productTeams {
		if err := odm_model.RefreshProductTeamSyncTarget(ctx, teamID); err != nil {
			return nil, err
		}
	}

	// Department leader and material category owner.
	if err := move(new(odm_model.Department), "leader_user_id"); err != nil {
		return nil, err
	}
	if err := move(new(odm_model.Category), "material_owner_id"); err != nil {
		return nil, err
	}

	// Direct reports now report to the successor; the successor, if one of
	// them, reports to the leaving person's own supervisor instead.
	reports := make([]*odm_model.UserOrg, 0, 8)
	if err := e.Where("supervisor_user_id = ?", userID).Find(&reports); err != nil {
		return nil, err
	}
	for _, report := range reports {
		next := successorID
		if report.UserID == successorID {
			next = leaving.SupervisorUserID
			if next == successorID || next > 0 && requireOrgCandidate(ctx, next) != nil {
				next = 0
			}
		}
		if err := savePersonOrganization(ctx, report.UserID, OrganizationPersonInput{SupervisorUserID: &next}); err != nil {
			return nil, err
		}
	}
	return changes, nil
}

// notifyOffboardedProjectTask tells the successor about a task handed over.
func notifyOffboardedProjectTask(ctx context.Context, actor *user_model.User, change *offboardingTaskChange) {
	notifyReassignedProjectTask(ctx, actor, change.Task, change.PreviousID, change.PreviousStatus, TaskAssignReasonOffboarded)
}
