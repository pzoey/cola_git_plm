// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	audit_model "gitea.dev/models/audit"
	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/optional"
	"gitea.dev/modules/util"
	"gitea.dev/services/audit"
	user_service "gitea.dev/services/user"
)

// Resignation handover (离职交接). One person leaves: their account is marked
// resigned and can no longer sign in, and the business records they own or
// maintain are handed to one successor in a single transaction. The account is
// not deleted and is_active is not changed, so history keeps showing the name.
//
// T33 ORG-06/07: the records are moved by the unified ownership transfer
// (ownership_transfer.go, categories by the ORG-03 declarations); the open
// work tasks follow the same successor (T25 team rule), and the pending
// approval tasks are reassigned to the successor as 「转办」
// (approval_transfer.go, enterprise administrators only). All of it runs in
// one transaction: any failure rolls everything back and the message names
// the record and the reason. Not handed over: fixed users in task templates,
// mail and records owned through another object (products through the
// opportunity owner).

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
// Rows lists the first records of the kind, More the number not listed.
type OffboardingItem struct {
	Code  string         `json:"code"`
	Label string         `json:"label"`
	Count int64          `json:"count"`
	Rows  []*HandoverRow `json:"rows,omitempty"`
	More  int64          `json:"more,omitempty"`
}

// OffboardingApproval is one open approval task of the person; it is
// reassigned to the successor with the resignation (ORG-07).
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
	// CanTransferApprovals: the signed-in operator may reassign approvals.
	CanTransferApprovals bool `json:"can_transfer_approvals"`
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

func listPendingApprovals(ctx context.Context, userID int64) ([]*OffboardingApproval, error) {
	// Only tasks of running instances at their current step: a task left
	// pending by an old return is not work to hand over (APR-02).
	tasks, err := odm_model.ListOpenApprovalTasksOfUser(ctx, userID)
	if err != nil {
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

// PreviewOffboarding returns the resignation dialog data of one person: the
// same department successors, the number and first rows of every record kind
// (open work tasks included) and the open approval tasks.
func PreviewOffboarding(ctx context.Context, actor *user_model.User, userID int64) (*OffboardingPreview, error) {
	user, err := organizationUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	row, err := getUserOrg(ctx, userID)
	if err != nil {
		return nil, err
	}
	preview := &OffboardingPreview{UserID: user.ID, Name: user.Name, FullName: user.FullName,
		DepartmentID: row.DepartmentID, Resigned: row.EmploymentStatus == orgResigned,
		CanTransferApprovals: CanTransferApprovals(ctx, actor)}
	if row.DepartmentID > 0 {
		if department, err := GetDepartment(ctx, row.DepartmentID); err == nil {
			preview.DepartmentName = department.Name
		}
	}
	if preview.Candidates, err = sameDepartmentCandidates(ctx, userID, row.DepartmentID); err != nil {
		return nil, err
	}
	categories, err := previewOwnership(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, category := range categories {
		preview.Items = append(preview.Items, &OffboardingItem{Code: category.Code, Label: category.Label,
			Count: category.Count, Rows: category.Rows, More: category.More()})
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

// ResignPerson marks one person resigned and hands their records, open work
// tasks and pending approvals to the successor in one transaction. The route
// checks odm:admin_users:resign; reassigning approvals additionally needs an
// enterprise administrator (D9), so an operator without that right is refused
// when the person still has pending approvals. Task notices, the approval
// notice and the Git access reconciliation run after the commit.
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
	op := &ownershipTransfer{FromID: userID, To: successor, Leaving: leaving, Moved: map[string]int64{}, Projects: map[int64]bool{}}
	var approvalInstances []int64
	err = withOrganizationWrite(ctx, func(ctx context.Context) error {
		approvals, err := listPendingApprovals(ctx, userID)
		if err != nil {
			return err
		}
		if len(approvals) > 0 && !CanTransferApprovals(ctx, actor) {
			return invalidOffboarding("该人员还有 %d 条待处理审批，审批转办只能由企业管理员办理；请由企业管理员办理离职，或先处理这些审批", len(approvals))
		}
		result.PendingApprovals = approvals
		if err := runOwnershipTransfer(ctx, op); err != nil {
			return err
		}
		taskIDs := make([]int64, 0, len(approvals))
		for _, approval := range approvals {
			taskIDs = append(taskIDs, approval.TaskID)
		}
		if approvalInstances, err = transferApprovalTasks(ctx, actor, userID, successor, taskIDs, "离职"); err != nil {
			return err
		}
		resigned := orgResigned
		if err := savePersonOrganization(withTrustedResignation(ctx), userID, OrganizationPersonInput{EmploymentStatus: &resigned}); err != nil {
			return err
		}
		if !user.ProhibitLogin {
			if err := user_service.UpdateAuth(ctx, user, &user_service.UpdateAuthOptions{ProhibitLogin: optional.Some(true)}); err != nil {
				return organizationAccountError(err)
			}
		}
		if err := confirmResignationPending(ctx, actor, userID); err != nil {
			return err
		}
		result.Items = make([]*OffboardingItem, 0, len(op.Moved))
		for _, def := range ownershipCategories() {
			result.Items = append(result.Items, &OffboardingItem{Code: def.Code, Label: def.Label, Count: op.Moved[def.Code]})
		}
		summaryJSON, err := json.Marshal(op.Moved)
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
		audit.RecordAs(ctx, actor, audit_model.ODMHandoverExecute, nil, "user_id", userID, "kind", "resign",
			"receiver_id", successor.ID, "moved", op.Moved, "approvals", len(approvals), "record_id", record.ID)
		return nil
	})
	if err != nil {
		return nil, err
	}

	// After commit: notices and the Gitea team sync never undo the handover.
	for _, change := range op.Tasks {
		notifyReassignedProjectTask(ctx, actor, change.Task, change.PreviousID, change.PreviousStatus, TaskAssignReasonOffboarded)
	}
	for projectID := range op.Projects {
		SyncOpportunityProductGitAccess(ctx, projectID)
	}
	notifyApprovalTransferred(ctx, approvalInstances, successor.ID)
	return result, nil
}

// confirmResignationPending closes the DingTalk 「人员状态待处理」 records of
// the person that announce the resignation just handled: they become
// confirmed, and the employment status is again a DingTalk-derived value.
func confirmResignationPending(ctx context.Context, actor *user_model.User, userID int64) error {
	affected, err := db.GetEngine(ctx).Table(new(odm_model.OrgPendingChange)).
		Where("user_id = ? AND kind = ? AND status = ? AND to_status = ?", userID,
			odm_model.OrgPendingEmploymentChange, odm_model.OrgPendingOpen, orgResigned).
		Update(map[string]any{"status": odm_model.OrgPendingConfirmed, "resolved_by": actor.ID, "resolved_at": time.Now()})
	if err != nil || affected == 0 {
		return err
	}
	_, err = db.GetEngine(ctx).Table(new(odm_model.UserOrg)).Where("user_id = ?", userID).
		Update(map[string]any{"employment_override": false})
	return err
}
