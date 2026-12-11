// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// Code-generated flows (T34). An instance with a FlowKind has no flow
// definition: its steps are built by the business service and frozen in the
// approver snapshot like any other instance, and it runs through the same
// engine (tasks, records, add/advance, withdraw, resignation transfer). The
// flow kind only narrows what users may do on it.

// approvalCodeFlow is the behaviour of one code-generated flow kind.
type approvalCodeFlow struct {
	// Label names the flow in refusals, e.g. 「线索评审」.
	Label string
	// ValidateDecision runs under the instance lock before an approve or a
	// return of a normal task. It must accept a task the current assignee
	// received through a resignation transfer.
	ValidateDecision func(ctx context.Context, instance *odm_model.ApprovalInstance, task *odm_model.ApprovalTask, action string, actor *user_model.User) error
	// ResolveStep may replace the frozen assignees of a later step right
	// before its tasks are created, e.g. when the frozen person has left
	// and the work was handed over.
	ResolveStep func(ctx context.Context, instance *odm_model.ApprovalInstance, step *ApprovalStepSnapshot) error
	// BuildSnapshot replaces the business adapter snapshot: the frozen
	// submission of the whole sheet.
	BuildSnapshot func(ctx context.Context, instance *odm_model.ApprovalInstance) (*ApprovalSnapshot, error)
	// ApplyApproved runs in the decision transaction after the business row
	// is approved: it makes the rest of the sheet effective.
	ApplyApproved func(ctx context.Context, instance *odm_model.ApprovalInstance, operatorID int64) error
	// Release runs, after the business adapter release, when the instance is
	// returned or withdrawn.
	Release func(ctx context.Context, instance *odm_model.ApprovalInstance) error
}

var approvalCodeFlows = map[string]*approvalCodeFlow{}

func registerApprovalCodeFlow(kind string, flow *approvalCodeFlow) {
	approvalCodeFlows[kind] = flow
}

// errApprovalAdminApproveRefused refuses an administrator approve of a
// code-generated flow; only the administrator return is kept.
var errApprovalAdminApproveRefused = errors.New("线索评审不支持管理员直接通过，只能由团队确认和负责人审批；管理员只能退回")

// errApprovalCodeFlowResubmit refuses the generic resubmit of a
// code-generated flow; it is resubmitted from its own business page.
var errApprovalCodeFlowResubmit = errors.New("线索评审请在线索草稿中修改后重新提交，不能从通用审批重新提交")

// checkCodeFlowAction applies the user action rules of a code-generated flow.
// User transfer and add-sign are refused (the resignation handover moves
// tasks through reassignApprovalTask directly and is not affected), and an
// acknowledge step can only be acknowledged.
func checkCodeFlowAction(ctx context.Context, instance *odm_model.ApprovalInstance, task *odm_model.ApprovalTask, action string, actor *user_model.User) error {
	if instance == nil || instance.FlowKind == "" {
		return nil
	}
	flow := approvalCodeFlows[instance.FlowKind]
	label := "该审批"
	if flow != nil && flow.Label != "" {
		label = flow.Label
	}
	switch action {
	case ApprovalUserActionTransfer, ApprovalUserActionAddSign:
		return approvalRule("%s不支持转办和加签；人员离职时由离职交接统一转办", label)
	case ApprovalUserActionReturn:
		if task.StepKind == odm_model.ApprovalStepKindAcknowledge {
			return approvalRule("团队确认只能「知悉并确认」；如需修改，请联系申请人撤回后重新提交")
		}
	}
	if flow != nil && flow.ValidateDecision != nil && task.TaskKind != odm_model.ApprovalTaskKindAddSign {
		return flow.ValidateDecision(ctx, instance, task, action, actor)
	}
	return nil
}

// resolveCodeFlowStep lets a code-generated flow adjust a step before its
// tasks are created; definition-based instances are untouched.
func resolveCodeFlowStep(ctx context.Context, instance *odm_model.ApprovalInstance, step *ApprovalStepSnapshot) error {
	if instance == nil || instance.FlowKind == "" || step == nil {
		return nil
	}
	if flow := approvalCodeFlows[instance.FlowKind]; flow != nil && flow.ResolveStep != nil {
		return flow.ResolveStep(ctx, instance, step)
	}
	return nil
}

// codeFlowOf returns the registered behaviour of the instance's flow kind.
func codeFlowOf(instance *odm_model.ApprovalInstance) *approvalCodeFlow {
	if instance == nil || instance.FlowKind == "" {
		return nil
	}
	return approvalCodeFlows[instance.FlowKind]
}

// applyCodeFlowApproved makes the rest of a code-generated sheet effective in
// the decision transaction.
func applyCodeFlowApproved(ctx context.Context, instance *odm_model.ApprovalInstance, operatorID int64) error {
	if flow := codeFlowOf(instance); flow != nil && flow.ApplyApproved != nil {
		return flow.ApplyApproved(ctx, instance, operatorID)
	}
	return nil
}

// releaseCodeFlow releases what a returned or withdrawn code-generated sheet
// reserved.
func releaseCodeFlow(ctx context.Context, instance *odm_model.ApprovalInstance) error {
	if flow := codeFlowOf(instance); flow != nil && flow.Release != nil {
		return flow.Release(ctx, instance)
	}
	return nil
}
