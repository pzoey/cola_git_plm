// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
)

// Approval reassignment (转办, T33 ORG-07, D9). Only inside the resignation
// handover and only by an enterprise administrator: the assignee of an open
// odm_approval_task changes to the receiver and a 「转办」 row is written to
// odm_approval_record. Comments, decided tasks, the current step and the
// instance status are kept; nothing is approved automatically. It runs in the
// handover transaction, so any failure rolls the whole handover back.

// approvalTransferAllowed reports whether actor may reassign approvals: a
// site administrator, or a holder of the enterprise or system administrator role.
func approvalTransferAllowed(ctx context.Context, actor *user_model.User) (bool, error) {
	if actor == nil || actor.ID <= 0 {
		return false, nil
	}
	if actor.IsAdmin {
		return true, nil
	}
	for _, code := range []string{odm_model.RoleCodeEnterpriseAdmin, odm_model.RoleCodeSystemAdmin} {
		ok, err := odm_model.UserHoldsRoleCode(ctx, actor.ID, code)
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// CanTransferApprovals is approvalTransferAllowed for the resignation dialog.
func CanTransferApprovals(ctx context.Context, actor *user_model.User) bool {
	ok, err := approvalTransferAllowed(ctx, actor)
	if err != nil {
		log.Error("Check approval transfer permission of user %d: %v", actor.ID, err)
	}
	return ok
}

// approvalStepRoleCode returns the role an approver of the step must hold, or
// "" when the step is not a role node.
func approvalStepRoleCode(ctx context.Context, instance *odm_model.ApprovalInstance, stepIndex int) (string, error) {
	if instance.DefinitionID <= 0 {
		return "", nil
	}
	definition, err := odm_model.GetApprovalDefinitionByID(ctx, instance.DefinitionID)
	if err != nil {
		return "", err
	}
	spec := new(ApprovalFlowSpec)
	if err := json.Unmarshal([]byte(definition.DefinitionJSON), spec); err != nil {
		return "", fmt.Errorf("审批流程定义无法解析: %w", err)
	}
	if stepIndex < 1 || stepIndex > len(spec.Steps) {
		return "", nil
	}
	approver := spec.Steps[stepIndex-1].Approver
	if approver.Type == ApprovalApproverTypeRole || approver.Type == ApprovalApproverTypeDepartmentRole {
		return approver.RoleCode, nil
	}
	return "", nil
}

// transferApprovalTasks reassigns the selected open tasks of fromID to the
// receiver inside the caller's transaction and returns the instances to
// notify after commit.
func transferApprovalTasks(ctx context.Context, actor *user_model.User, fromID int64, receiver *user_model.User, taskIDs []int64, kindLabel string) ([]int64, error) {
	if len(taskIDs) == 0 {
		return nil, nil
	}
	allowed, err := approvalTransferAllowed(ctx, actor)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, invalidOrg("审批转办只能由企业管理员在交接中办理")
	}
	if receiver == nil {
		return nil, invalidOrg("转办审批须选择接收人")
	}
	if err := requireApproverCandidate(ctx, receiver.ID); err != nil {
		return nil, invalidOrg(err.Error())
	}
	from := fmt.Sprintf("#%d", fromID)
	if u, err := user_model.GetUserByID(ctx, fromID); err == nil {
		from = u.DisplayName()
	}
	e := db.GetEngine(ctx)
	seen := map[int64]bool{}
	instances := make([]int64, 0, len(taskIDs))
	for _, taskID := range taskIDs {
		if seen[taskID] {
			continue
		}
		seen[taskID] = true
		task, err := odm_model.GetApprovalTaskByID(ctx, taskID)
		if err != nil {
			return nil, invalidOrg("所选审批任务不存在，请刷新预览")
		}
		if task.AssigneeID != fromID || task.Status != odm_model.ApprovalTaskStatusPending {
			return nil, invalidOrg(fmt.Sprintf("审批任务 #%d 已处理或已不属于当事人，本次交接已整体回滚，请刷新预览", task.ID))
		}
		instance, err := odm_model.LockApprovalInstance(ctx, task.InstanceID)
		if err != nil {
			return nil, err
		}
		title := strings.TrimSpace(instance.BusinessTitle)
		if title == "" {
			title = fmt.Sprintf("#%d", instance.ID)
		}
		if instance.Status != odm_model.ApprovalInstanceStatusPending || instance.CurrentStep != task.StepIndex {
			return nil, invalidOrg(fmt.Sprintf("审批「%s」已推进或结束，本次交接已整体回滚，请刷新预览", title))
		}
		roleCode, err := approvalStepRoleCode(ctx, instance, task.StepIndex)
		if err != nil {
			return nil, err
		}
		if roleCode != "" {
			holds, err := odm_model.UserHoldsRoleCode(ctx, receiver.ID, roleCode)
			if err != nil {
				return nil, err
			}
			if !holds {
				return nil, invalidOrg(fmt.Sprintf("审批「%s」第 %d 级是角色节点，接收人未持有该角色，不能转办", title, task.StepIndex))
			}
		}
		onStep, err := e.Where("instance_id = ? AND step_index = ? AND assignee_id = ?", task.InstanceID, task.StepIndex, receiver.ID).
			Exist(new(odm_model.ApprovalTask))
		if err != nil {
			return nil, err
		}
		if onStep {
			return nil, invalidOrg(fmt.Sprintf("接收人已是审批「%s」第 %d 级的审批人，不能转办", title, task.StepIndex))
		}
		// odm_approval_record is unique per instance, task, action and operator.
		again, err := e.Where("instance_id = ? AND task_id = ? AND action = ? AND operator_id = ?",
			task.InstanceID, task.ID, odm_model.ApprovalActionTransfer, actor.ID).Exist(new(odm_model.ApprovalRecord))
		if err != nil {
			return nil, err
		}
		if again {
			return nil, invalidOrg(fmt.Sprintf("审批「%s」的这条任务你已转办过一次，请由其他企业管理员办理", title))
		}
		affected, err := e.Table(new(odm_model.ApprovalTask)).
			Where("id = ? AND assignee_id = ? AND status = ?", task.ID, fromID, odm_model.ApprovalTaskStatusPending).
			Update(map[string]any{"assignee_id": receiver.ID, "assignee_name": receiver.DisplayName()})
		if err != nil {
			return nil, err
		}
		if affected != 1 {
			return nil, invalidOrg(fmt.Sprintf("审批「%s」在办理过程中被处理，本次交接已整体回滚，请刷新预览", title))
		}
		detail := fmt.Sprintf("%s交接：第 %d 级（%s）由 %s 转办给 %s", kindLabel, task.StepIndex, task.StepName, from, receiver.DisplayName())
		if err := odm_model.CreateApprovalRecord(ctx, &odm_model.ApprovalRecord{
			InstanceID: instance.ID, TaskID: task.ID, StepIndex: task.StepIndex,
			Action: odm_model.ApprovalActionTransfer, OperatorID: actor.ID, OperatorName: actor.Name,
			Comment: detail, Detail: detail,
		}); err != nil {
			return nil, err
		}
		instances = append(instances, instance.ID)
	}
	return instances, nil
}

// notifyApprovalTransferred tells the receiver about the reassigned tasks.
func notifyApprovalTransferred(ctx context.Context, instanceIDs []int64, receiverID int64) {
	for _, id := range instanceIDs {
		instance, err := odm_model.GetApprovalInstanceByID(ctx, id)
		if err != nil {
			log.Warn("Load approval %d for transfer notice failed: %v", id, err)
			continue
		}
		content := fmt.Sprintf("【ColaFlow】审批转办：%s「%s」第 %d 级已转由你审批。%s",
			approvalObjectDisplayName(instance.BusinessType), approvalDisplayTitle(instance), instance.CurrentStep,
			approvalInstanceLink(instance.ID))
		sendApprovalNotification(ctx, instance, []int64{receiverID}, content)
	}
}
