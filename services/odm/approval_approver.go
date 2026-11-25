// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// ResolveApprovalStepAssignees turns one declared step into the concrete
// assignees of one submission. An unresolvable approver is an error, never a
// silent skip: an approval without an approver would approve itself.
func ResolveApprovalStepAssignees(ctx context.Context, step ApprovalStepSpec, objectCode string, initiatorID, businessID int64) ([]ApprovalAssignee, error) {
	assignees := make([]ApprovalAssignee, 0, 4)
	appendUser := func(userID int64) error {
		if userID <= 0 {
			return nil
		}
		for _, existing := range assignees {
			if existing.UserID == userID {
				return nil
			}
		}
		user, err := user_model.GetUserByID(ctx, userID)
		if err != nil {
			return fmt.Errorf("审批人 %d 不存在", userID)
		}
		if !user.IsActive || user.ProhibitLogin {
			return fmt.Errorf("审批人 %s 的账号不可用", user.Name)
		}
		assignees = append(assignees, ApprovalAssignee{UserID: user.ID, UserName: user.Name})
		return nil
	}

	switch step.Approver.Type {
	case ApprovalApproverTypeUser:
		for _, id := range step.Approver.UserIDs {
			if err := appendUser(id); err != nil {
				return nil, err
			}
		}
	case ApprovalApproverTypeRole:
		role, err := enabledRoleByCode(ctx, step.Approver.RoleCode)
		if err != nil {
			return nil, err
		}
		userIDs, err := odm_model.ListRoleMemberIDs(ctx, role.ID)
		if err != nil {
			return nil, err
		}
		for _, id := range userIDs {
			if err := appendUser(id); err != nil {
				return nil, err
			}
		}
		if len(assignees) == 0 {
			return nil, fmt.Errorf("角色 %s 没有可用成员，无法确定审批人", role.Name)
		}
	case ApprovalApproverTypeDepartmentRole:
		role, err := enabledRoleByCode(ctx, step.Approver.RoleCode)
		if err != nil {
			return nil, err
		}
		org, err := getUserOrg(ctx, initiatorID)
		if err != nil {
			return nil, err
		}
		if org.DepartmentID <= 0 {
			return nil, fmt.Errorf("发起人%s还没有归属部门，无法按部门角色审批", initiatorDisplayName(ctx, initiatorID))
		}
		departmentIDs, err := DepartmentIDs(ctx, org.DepartmentID, true)
		if err != nil {
			return nil, err
		}
		if len(departmentIDs) == 0 {
			departmentIDs = []int64{org.DepartmentID}
		}
		userIDs, err := roleMemberIDsInDepartments(ctx, role.ID, departmentIDs)
		if err != nil {
			return nil, err
		}
		for _, id := range userIDs {
			if err := appendUser(id); err != nil {
				return nil, err
			}
		}
		if len(assignees) == 0 {
			return nil, fmt.Errorf("发起人所属部门内没有角色 %s 的在职成员，无法确定审批人", role.Name)
		}
	case ApprovalApproverTypeDepartmentHead:
		org, err := getUserOrg(ctx, initiatorID)
		if err != nil {
			return nil, err
		}
		if org.DepartmentID <= 0 {
			return nil, fmt.Errorf("发起人%s还没有归属部门，无法确定部门负责人", initiatorDisplayName(ctx, initiatorID))
		}
		department, err := GetDepartment(ctx, org.DepartmentID)
		if err != nil {
			return nil, err
		}
		if department.LeaderUserID <= 0 {
			return nil, fmt.Errorf("部门%s没有设置负责人，无法提交审批", department.Name)
		}
		if err := appendUser(department.LeaderUserID); err != nil {
			return nil, err
		}
	case ApprovalApproverTypeSupervisor:
		org, err := getUserOrg(ctx, initiatorID)
		if err != nil {
			return nil, err
		}
		if org.SupervisorUserID <= 0 {
			return nil, fmt.Errorf("发起人%s没有设置直属上级，无法提交审批", initiatorDisplayName(ctx, initiatorID))
		}
		if err := appendUser(org.SupervisorUserID); err != nil {
			return nil, err
		}
	case ApprovalApproverTypeBusinessOwner:
		ownerID, err := ResolveApprovalBusinessOwner(ctx, objectCode, businessID)
		if err != nil {
			return nil, err
		}
		if ownerID <= 0 {
			return nil, errors.New("业务对象没有负责人，无法提交审批")
		}
		if err := appendUser(ownerID); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("审批人类型 %q 不受支持", step.Approver.Type)
	}

	if len(assignees) == 0 {
		return nil, errors.New("审批节点没有解析出审批人")
	}
	return assignees, nil
}

func initiatorDisplayName(ctx context.Context, userID int64) string {
	user, err := user_model.GetUserByID(ctx, userID)
	if err != nil || user == nil {
		return fmt.Sprintf("#%d", userID)
	}
	if user.FullName != "" {
		return user.FullName
	}
	return user.Name
}

// roleMemberIDsInDepartments returns the members of one role inside the given
// departments, using one query instead of one per department.
func roleMemberIDsInDepartments(ctx context.Context, roleID int64, departmentIDs []int64) ([]int64, error) {
	userIDs := make([]int64, 0, 8)
	if roleID <= 0 || len(departmentIDs) == 0 {
		return userIDs, nil
	}
	if err := db.GetEngine(ctx).Table("odm_user_role").
		Join("INNER", "odm_user_org", "odm_user_org.user_id = odm_user_role.user_id").
		Where("odm_user_role.role_id = ?", roleID).
		In("odm_user_org.department_id", departmentIDs).
		OrderBy("odm_user_role.user_id ASC").
		Cols("odm_user_role.user_id").
		Find(&userIDs); err != nil {
		return nil, fmt.Errorf("查询部门角色成员失败: %w", err)
	}
	return userIDs, nil
}

// BuildApprovalSnapshot resolves every step once and stores the result, so a
// later role or department change never alters a running approval.
func BuildApprovalSnapshot(ctx context.Context, spec *ApprovalFlowSpec, objectCode string, initiatorID, businessID int64) ([]ApprovalStepSnapshot, error) {
	steps := make([]ApprovalStepSnapshot, 0, len(spec.Steps))
	for i, step := range spec.Steps {
		assignees, err := ResolveApprovalStepAssignees(ctx, step, objectCode, initiatorID, businessID)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", step.Name, err)
		}
		steps = append(steps, ApprovalStepSnapshot{
			StepIndex: i + 1,
			StepName:  step.Name,
			Assignees: assignees,
		})
	}
	return steps, nil
}

func encodeApprovalSnapshot(steps []ApprovalStepSnapshot) (string, error) {
	raw, err := json.Marshal(steps)
	if err != nil {
		return "", fmt.Errorf("保存审批人快照失败: %w", err)
	}
	return string(raw), nil
}

// DecodeApprovalSnapshot reads the frozen approvers of one instance.
func DecodeApprovalSnapshot(raw string) ([]ApprovalStepSnapshot, error) {
	steps := make([]ApprovalStepSnapshot, 0, 4)
	if raw == "" {
		return steps, nil
	}
	if err := json.Unmarshal([]byte(raw), &steps); err != nil {
		return nil, fmt.Errorf("审批人快照损坏: %w", err)
	}
	return steps, nil
}
