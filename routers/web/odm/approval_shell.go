// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"strings"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// approvalShellView is the payload of the shared three-part approval page
// (APR-04): the approval header, the frozen business document and the sticky
// action area. The ODM UI kit renders the same components with sample data.
type approvalShellView struct {
	InstanceID  int64
	Eyebrow     string
	BackURL     string
	Title       string
	StatusText  string
	StatusTone  string
	Meta        []approvalShellMeta
	Nodes       []approvalShellNode
	History     []approvalShellHistory
	HistoryOpen bool

	// Document: the submission snapshot and the renderer chosen from the
	// whitelist. Snapshot nil means an instance submitted before snapshots.
	Snapshot      *odm_service.ApprovalSnapshot
	Renderer      string
	SnapshotError string
	BusinessURL   string

	Actions approvalShellActions
}

type approvalShellMeta struct {
	Label string
	Value string
}

// approvalShellNode is one flow node; State is done, current, pending or stopped.
type approvalShellNode struct {
	Title     string
	People    string
	State     string
	StateText string
}

type approvalShellHistory struct {
	Time       string
	ActionText string
	Operator   string
	Detail     string
	Comment    string
}

// approvalShellActions lists what the current user may do. The flags come
// from odm_service.ApprovalAllowedActions; the template renders nothing else.
type approvalShellActions struct {
	Any            bool
	Admin          bool
	AddSignTask    bool
	CurrentNode    string
	Notice         string
	FormAction     string
	TraceID        string
	RequestID      string
	Version        int
	Approve        bool
	Return         bool
	Transfer       bool
	AddSign        bool
	ApproveLabel   string
	ReturnLabel    string
	ApproveConfirm string
	ReturnConfirm  string
	CanResubmit    bool
	Withdrawn      bool
	ResubmitURL    string
	CanWithdraw    bool
	WithdrawURL    string
	// ResubmitLink replaces the resubmit form with a link to the business
	// page (T34 lead review: the lead draft). WithdrawLabel renames the
	// withdraw section.
	ResubmitLink  string
	WithdrawLabel string
}

func approvalInstanceStatusView(status string) (string, string) {
	switch status {
	case odm_model.ApprovalInstanceStatusPending:
		return "审批中", "pending"
	case odm_model.ApprovalInstanceStatusApproved:
		return "已通过", "approved"
	case odm_model.ApprovalInstanceStatusReturned:
		return "已退回", "returned"
	}
	return "已取消", "stopped"
}

func approvalTaskStatusText(task *odm_model.ApprovalTask) string {
	switch task.Status {
	case odm_model.ApprovalTaskStatusPending:
		return "待处理"
	case odm_model.ApprovalTaskStatusWaitingAddSign:
		return "等待加签意见"
	case odm_model.ApprovalTaskStatusApproved:
		if task.TaskKind == odm_model.ApprovalTaskKindAddSign {
			return "加签同意"
		}
		return "已同意"
	case odm_model.ApprovalTaskStatusReturned:
		if task.TaskKind == odm_model.ApprovalTaskKindAddSign {
			return "加签不同意"
		}
		return "已退回"
	}
	return "已关闭"
}

// approvalRecordActionText names one record action for the flow history.
func approvalRecordActionText(action string) string {
	switch action {
	case odm_model.ApprovalActionSubmit:
		return "提交"
	case odm_model.ApprovalActionAcknowledge:
		return "知悉并确认"
	case odm_model.ApprovalActionApprove:
		return "同意"
	case odm_model.ApprovalActionReturn:
		return "退回"
	case odm_model.ApprovalActionAdminApprove:
		return "管理员通过"
	case odm_model.ApprovalActionAdminReturn:
		return "管理员退回"
	case odm_model.ApprovalActionWithdraw:
		return "撤回"
	case odm_model.ApprovalActionTransfer:
		return "转办"
	case odm_model.ApprovalActionAddSign:
		return "加签"
	case odm_model.ApprovalActionAddSignAgree:
		return "加签同意"
	case odm_model.ApprovalActionAddSignDisagree:
		return "加签不同意"
	case odm_model.ApprovalActionNotifyFailed:
		return "通知失败"
	}
	return action
}

// buildApprovalShell assembles the header and history of one instance. The
// document and the actions are filled by the caller.
func buildApprovalShell(ctx *context.Context, view *approvalInstanceView, admin bool) *approvalShellView {
	instance := view.Instance
	shell := &approvalShellView{InstanceID: instance.ID, Title: instance.BusinessTitle, BusinessURL: view.BusinessURL}
	if strings.TrimSpace(shell.Title) == "" {
		shell.Title = fmt.Sprintf("#%d", instance.BusinessID)
	}
	if admin {
		shell.Eyebrow, shell.BackURL = "审批管理", setting.AppSubURL+"/-/admin/odm/approvals"
	} else {
		shell.Eyebrow, shell.BackURL = "我的审批", setting.AppSubURL+"/-/approvals"
	}
	shell.StatusText, shell.StatusTone = approvalInstanceStatusView(instance.Status)

	initiator := fmt.Sprintf("#%d", instance.InitiatedBy)
	if user, err := user_model.GetUserByID(ctx, instance.InitiatedBy); err == nil {
		initiator = user.DisplayName()
	}
	execution := map[string]string{
		odm_model.ApprovalExecutionSucceeded: "已生效",
		odm_model.ApprovalExecutionFailed:    "生效失败",
		odm_model.ApprovalExecutionRunning:   "生效中",
	}[instance.ExecutionStatus]
	shell.Meta = []approvalShellMeta{
		{Label: "业务对象", Value: approvalObjectName(instance.BusinessType)},
		{Label: "发起人", Value: initiator},
		{Label: "提交时间", Value: instance.CreatedAt.Format("2006-01-02 15:04")},
		{Label: "流程版本", Value: fmt.Sprintf("v%d", instance.DefinitionVersion)},
	}
	if instance.Status == odm_model.ApprovalInstanceStatusApproved && execution != "" {
		shell.Meta = append(shell.Meta, approvalShellMeta{Label: "业务生效", Value: execution})
	}

	shell.Nodes = append(shell.Nodes, approvalShellNode{Title: "发起", People: initiator, State: "done", StateText: instance.CreatedAt.Format("01-02 15:04")})
	for _, step := range view.Steps {
		node := approvalShellNode{Title: step.StepName}
		if node.Title == "" {
			node.Title = fmt.Sprintf("第 %d 级", step.StepIndex)
		}
		people := make([]string, 0, len(step.Assignees))
		for _, row := range view.Tasks {
			task := row.Task
			if task.StepIndex != step.StepIndex {
				continue
			}
			label := task.AssigneeName
			if task.TaskKind == odm_model.ApprovalTaskKindAddSign {
				label += "（加签）"
			}
			people = append(people, label+" · "+approvalTaskStatusText(task))
		}
		if len(people) == 0 {
			for _, assignee := range step.Assignees {
				people = append(people, assignee.UserName)
			}
		}
		node.People = strings.Join(people, "、")
		switch {
		case instance.Status == odm_model.ApprovalInstanceStatusApproved || step.StepIndex < instance.CurrentStep:
			node.State, node.StateText = "done", "已完成"
		case step.StepIndex == instance.CurrentStep && instance.Status == odm_model.ApprovalInstanceStatusPending:
			node.State, node.StateText = "current", "进行中"
		case step.StepIndex == instance.CurrentStep:
			node.State, node.StateText = "stopped", shell.StatusText
		default:
			node.State, node.StateText = "pending", "未开始"
		}
		shell.Nodes = append(shell.Nodes, node)
	}

	for i := len(view.Records) - 1; i >= 0; i-- {
		record := view.Records[i]
		shell.History = append(shell.History, approvalShellHistory{
			Time:       record.CreatedAt.Format("2006-01-02 15:04"),
			ActionText: approvalRecordActionText(record.Action),
			Operator:   record.OperatorName,
			Detail:     record.Detail,
			Comment:    record.Comment,
		})
	}
	shell.HistoryOpen = instance.Status != odm_model.ApprovalInstanceStatusPending
	return shell
}

// fillApprovalShellActions sets the action area of the current user from the
// allowed actions of the chosen task.
func fillApprovalShellActions(shell *approvalShellView, instance *odm_model.ApprovalInstance, task *odm_model.ApprovalTask, doerID int64) {
	a := &shell.Actions
	a.TraceID = odm_service.NewApprovalTraceID()
	a.RequestID = odm_service.NewApprovalTraceID()
	if task != nil {
		a.CurrentNode = task.StepName
		if a.CurrentNode == "" {
			a.CurrentNode = fmt.Sprintf("第 %d 级", task.StepIndex)
		}
		a.FormAction = fmt.Sprintf("%s/-/approvals/tasks/%d/decide", setting.AppSubURL, task.ID)
		a.Version = task.AssignmentVersion
		a.AddSignTask = task.TaskKind == odm_model.ApprovalTaskKindAddSign
		for _, action := range odm_service.ApprovalAllowedActions(instance, task, doerID) {
			switch action {
			case odm_service.ApprovalUserActionApprove:
				a.Approve = true
			case odm_service.ApprovalUserActionReturn:
				a.Return = true
			case odm_service.ApprovalUserActionTransfer:
				a.Transfer = true
			case odm_service.ApprovalUserActionAddSign:
				a.AddSign = true
			}
		}
		if task.Status == odm_model.ApprovalTaskStatusWaitingAddSign {
			a.Notice = "已发起加签，等待加签人给出意见；意见返回后你可以继续同意或退回。"
		}
	}
	if a.AddSignTask {
		a.ApproveLabel, a.ReturnLabel = "同意", "不同意"
		a.ApproveConfirm, a.ReturnConfirm = "确认提交同意意见？", "确认提交不同意意见？意见会交回原审批人。"
	} else {
		a.ApproveLabel, a.ReturnLabel = "同意", "不同意 · 退回"
		a.ApproveConfirm, a.ReturnConfirm = "确认同意本级审批？", "确认退回？本轮审批结束，申请人修改后可重新提交。"
	}
	// T34 lead review: the team step is 「知悉并确认」 only; the owner step
	// approves or returns the whole sheet.
	if task != nil && task.StepKind == odm_model.ApprovalStepKindAcknowledge {
		a.ApproveLabel = "知悉并确认"
		a.ApproveConfirm = "确认已查看本次线索评审的送审内容并知悉？"
		if a.Notice == "" && a.Approve {
			a.Notice = "团队确认只需「知悉并确认」，不能退回；如有意见请联系申请人撤回修改后重新提交。"
		}
	} else if instance != nil && instance.FlowKind == odm_model.ApprovalFlowKindLeadReview {
		a.ApproveLabel, a.ReturnLabel = "同意", "退回"
		a.ApproveConfirm = "确认同意？线索和首批工作事项将一起生效。"
		a.ReturnConfirm = "确认退回？本轮线索评审结束，生成的首批工作事项会释放，草稿保留，申请人修改后可重新提交。"
	}
	a.Any = a.Approve || a.Return || a.Transfer || a.AddSign || a.Notice != ""
}

// fillApprovalShellDocument reads the frozen submission snapshot. The page
// renders the document from the snapshot only, never from today's business
// row; an instance without one shows 「历史审批无送审快照」.
func fillApprovalShellDocument(shell *approvalShellView, instance *odm_model.ApprovalInstance) {
	snapshot, err := odm_service.DecodeApprovalBusinessSnapshot(instance)
	if err != nil {
		log.Error("approval instance %d: %v", instance.ID, err)
		shell.SnapshotError = "送审快照无法读取，请联系管理员。"
		return
	}
	shell.Snapshot = snapshot
	if snapshot != nil {
		shell.Renderer = odm_service.ApprovalSnapshotRenderer(snapshot)
		if shell.Renderer == "" {
			shell.SnapshotError = fmt.Sprintf("送审快照格式（%s v%d）暂不支持展示。", snapshot.DocumentType, snapshot.SchemaVersion)
		}
	}
}
