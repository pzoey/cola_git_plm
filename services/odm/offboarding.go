// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/util"
)

// Resignation handover (离职交接). One person leaves: their account is marked
// resigned and can no longer sign in, and the business records they own or
// maintain are handed to one successor in a single transaction. The account is
// not deleted and is_active is not changed, so history keeps showing the name.
//
// T33 ORG-06: the records are moved by the unified ownership transfer
// (ownership_transfer.go, categories by the ORG-03 declarations) and the
// flow lives in ExecuteHandover (handover.go). This file keeps the JSON
// dialog of the person list and the shared preview types. Not handed over:
// fixed users in task templates, mail and records owned through another
// object (products through the opportunity owner).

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

// OffboardingApproval is one open approval task of the person. The handover
// page can reassign it (ORG-07); otherwise it keeps its assignee.
type OffboardingApproval struct {
	TaskID        int64  `json:"task_id"`
	InstanceID    int64  `json:"instance_id"`
	BusinessType  string `json:"business_type"`
	BusinessTitle string `json:"business_title"`
	StepName      string `json:"step_name"`
	// Transferred: reassigned to the receiver in the handover (ORG-07).
	Transferred bool `json:"transferred"`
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
	categories, err := previewOwnership(ctx, userID)
	if err != nil {
		return nil, err
	}
	for _, category := range categories {
		preview.Items = append(preview.Items, &OffboardingItem{Code: category.Code, Label: category.Label, Count: category.Count})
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

// ResignPerson is the resignation dialog of the person list (JSON). It runs
// the unified handover (ExecuteHandover, kind resign) without a pending
// record; the per-row preview and the approval reassignment are on the
// handover page. The route checks odm:admin_users:resign.
func ResignPerson(ctx context.Context, actor *user_model.User, userID int64, input OffboardingInput) (*OffboardingResult, error) {
	result, err := ExecuteHandover(ctx, actor, userID, HandoverInput{
		Kind: odm_model.HandoverKindResign, ReceiverID: input.SuccessorID,
		CrossDepartment: input.CrossDepartment, Reason: input.Reason,
	})
	if err != nil {
		return nil, err
	}
	return &OffboardingResult{RecordID: result.RecordID, Items: handoverItems(result.Moved), PendingApprovals: result.PendingApprovals}, nil
}
