// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// Approval actions of an approver (APR-02). Every action of a task goes
// through ExecuteApprovalAction: one strict list of actions, one lock order
// (instance first, then the task is read again) and one compare-and-set on
// the task's assignee, status and assignment version.
const (
	ApprovalUserActionApprove  = "approve"
	ApprovalUserActionReturn   = "return"
	ApprovalUserActionTransfer = "transfer"
	ApprovalUserActionAddSign  = "add_sign"

	// ApprovalCommentMaxRunes caps every opinion and reason (approve, return,
	// transfer, add-sign, withdraw, administrator decision).
	ApprovalCommentMaxRunes = 500
	approvalRequestIDMaxLen = 120
)

// ApprovalActionInput is one action of the current user on one task.
type ApprovalActionInput struct {
	TaskID int64
	Action string
	// Comment is the opinion of an approve and the required reason of a
	// return, a transfer or an add-sign.
	Comment string
	// TargetUserID is the receiver of a transfer or the add-sign person.
	TargetUserID int64
	// ExpectedVersion is the assignment version the page was rendered with;
	// HasExpectedVersion is false for callers without a rendered page.
	ExpectedVersion    int
	HasExpectedVersion bool
	// RequestID comes from the rendered form. The same id sent twice for the
	// same task and action answers with the first result.
	RequestID string
	Actor     *user_model.User
	TraceID   string
}

// ApprovalActionResult reports what the action did.
type ApprovalActionResult struct {
	Instance *odm_model.ApprovalInstance
	Action   string
	// Duplicate is set when the request id was already used for this action.
	Duplicate bool
	// Advanced is set when the instance entered a new step or finished.
	Advanced bool
	// TargetUser is the transfer receiver or the add-sign person.
	TargetUser *user_model.User
	// NotifyUserID is the account to tell after the commit (transfer
	// receiver, add-sign person or the approver whose task resumed).
	NotifyUserID int64
	resumed      bool
}

// approvalRuleError is a refusal by the approval rules, as opposed to a
// storage failure. The handover flow shows it as its own validation message.
type approvalRuleError struct{ msg string }

func (e *approvalRuleError) Error() string { return e.msg }

func approvalRule(format string, args ...any) error {
	return &approvalRuleError{msg: fmt.Sprintf(format, args...)}
}

// approvalRequestKey turns a form request id into a record key.
func approvalRequestKey(requestID string) (string, error) {
	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return "", nil
	}
	if len(requestID) > approvalRequestIDMaxLen {
		return "", errors.New("审批请求标识不正确，请刷新页面后再操作")
	}
	return "req:" + requestID, nil
}

// approvalRecordMatchesAction reports whether a stored record answers a
// repeated request of the given action.
func approvalRecordMatchesAction(record *odm_model.ApprovalRecord, action string) bool {
	switch action {
	case ApprovalUserActionApprove:
		return record.Action == odm_model.ApprovalActionApprove || record.Action == odm_model.ApprovalActionAddSignAgree ||
			record.Action == odm_model.ApprovalActionAcknowledge
	case ApprovalUserActionReturn:
		return record.Action == odm_model.ApprovalActionReturn || record.Action == odm_model.ApprovalActionAddSignDisagree
	case ApprovalUserActionTransfer:
		return record.Action == odm_model.ApprovalActionTransfer
	case ApprovalUserActionAddSign:
		return record.Action == odm_model.ApprovalActionAddSign
	}
	return false
}

// ExecuteApprovalAction runs one approve, return, transfer or add-sign of the
// current user. Any other action is refused.
func ExecuteApprovalAction(ctx context.Context, input ApprovalActionInput) (*ApprovalActionResult, error) {
	if err := requireApprovalActor(input.Actor); err != nil {
		return nil, err
	}
	action := strings.TrimSpace(input.Action)
	switch action {
	case ApprovalUserActionApprove, ApprovalUserActionReturn, ApprovalUserActionTransfer, ApprovalUserActionAddSign:
	default:
		return nil, ErrApprovalUnknownAction
	}
	comment := strings.TrimSpace(input.Comment)
	if len([]rune(comment)) > ApprovalCommentMaxRunes {
		return nil, ErrApprovalCommentTooLong
	}
	switch {
	case action == ApprovalUserActionReturn && comment == "":
		return nil, ErrApprovalCommentRequired
	case action == ApprovalUserActionTransfer && comment == "":
		return nil, ErrApprovalTransferReasonRequired
	case action == ApprovalUserActionAddSign && comment == "":
		return nil, ErrApprovalAddSignReasonRequired
	}
	requestKey, err := approvalRequestKey(input.RequestID)
	if err != nil {
		return nil, err
	}
	first, err := odm_model.GetApprovalTaskByID(ctx, input.TaskID)
	if err != nil {
		return nil, err
	}

	var target *user_model.User
	if action == ApprovalUserActionTransfer || action == ApprovalUserActionAddSign {
		role := "转办接收人"
		if action == ApprovalUserActionAddSign {
			role = "加签人"
		}
		// 在职、可登录 and not resigned; the step rules are checked under the lock.
		target, err = RequireActiveStaff(ctx, input.TargetUserID, role)
		if err != nil {
			return nil, err
		}
		if target.ID == input.Actor.ID {
			return nil, fmt.Errorf("%s不能选择自己", role)
		}
	}

	result := &ApprovalActionResult{Action: action, TargetUser: target}
	err = db.WithTx(ctx, func(ctx context.Context) error {
		locked, err := odm_model.LockApprovalInstance(ctx, first.InstanceID)
		if err != nil {
			return err
		}
		result.Instance = locked
		if requestKey != "" {
			done, err := odm_model.GetApprovalRecordByRequestKey(ctx, requestKey)
			if err != nil {
				return err
			}
			if done != nil {
				if done.TaskID != first.ID || done.OperatorID != input.Actor.ID || !approvalRecordMatchesAction(done, action) {
					return ErrApprovalRequestReused
				}
				result.Duplicate = true
				return nil
			}
		}
		// Read the task again under the instance lock: a transfer, an add-sign
		// or a decision may have changed it since the first read.
		task, err := odm_model.GetApprovalTaskByID(ctx, first.ID)
		if err != nil {
			return err
		}
		if task.AssigneeID != input.Actor.ID {
			return ErrApprovalNotAssignee
		}
		if locked.Status != odm_model.ApprovalInstanceStatusPending {
			return ErrApprovalInstanceFinished
		}
		if locked.CurrentStep != task.StepIndex {
			return ErrApprovalStepChanged
		}
		switch task.Status {
		case odm_model.ApprovalTaskStatusPending:
		case odm_model.ApprovalTaskStatusWaitingAddSign:
			return ErrApprovalWaitingAddSign
		default:
			return ErrApprovalTaskChanged
		}
		if input.HasExpectedVersion && input.ExpectedVersion != task.AssignmentVersion {
			return ErrApprovalTaskChanged
		}
		if err := checkCodeFlowAction(ctx, locked, task, action, input.Actor); err != nil {
			return err
		}

		stepBefore := locked.CurrentStep
		act := approvalTaskAction{instance: locked, task: task, actor: input.Actor, comment: comment, requestKey: requestKey, target: target}
		switch action {
		case ApprovalUserActionApprove:
			if task.TaskKind == odm_model.ApprovalTaskKindAddSign {
				err = act.answerAddSign(ctx, true)
				result.NotifyUserID, result.resumed = act.resumedUserID, true
			} else {
				err = act.approve(ctx)
			}
		case ApprovalUserActionReturn:
			if task.TaskKind == odm_model.ApprovalTaskKindAddSign {
				err = act.answerAddSign(ctx, false)
				result.NotifyUserID, result.resumed = act.resumedUserID, true
			} else {
				err = act.giveBack(ctx)
			}
		case ApprovalUserActionTransfer:
			if task.TaskKind == odm_model.ApprovalTaskKindAddSign {
				return errors.New("加签人只需给出意见，不能转办")
			}
			err = reassignApprovalTask(ctx, approvalReassignArgs{
				instance: locked, task: task, fromID: input.Actor.ID, receiver: target, operator: input.Actor,
				comment: comment, requestKey: requestKey, checkLoop: true,
			})
			result.NotifyUserID = target.ID
		case ApprovalUserActionAddSign:
			if task.TaskKind == odm_model.ApprovalTaskKindAddSign {
				return errors.New("加签人不能再次加签")
			}
			err = act.addSign(ctx)
			result.NotifyUserID = target.ID
		}
		if err != nil {
			return err
		}
		result.Advanced = locked.Status != odm_model.ApprovalInstanceStatusPending || locked.CurrentStep != stepBefore
		return nil
	})
	if err != nil {
		var rule *approvalRuleError
		if errors.As(err, &rule) {
			return nil, errors.New(rule.msg)
		}
		return nil, err
	}
	if !result.Duplicate {
		afterApprovalAction(ctx, result)
	}
	return result, nil
}

// afterApprovalAction sends the post-commit notices. Only the people who have
// something new to do are told: the next step, the transfer receiver, the
// add-sign person, the approver whose task resumed, or the initiator.
func afterApprovalAction(ctx context.Context, result *ApprovalActionResult) {
	instance := result.Instance
	if instance == nil {
		return
	}
	switch {
	case instance.Status != odm_model.ApprovalInstanceStatusPending:
		afterApprovalDecision(ctx, instance)
	case result.Advanced:
		notifyApprovalPending(ctx, instance.ID)
	case result.Action == ApprovalUserActionTransfer && result.NotifyUserID > 0:
		notifyApprovalTransferred(ctx, []int64{instance.ID}, result.NotifyUserID)
	case result.Action == ApprovalUserActionAddSign && result.NotifyUserID > 0:
		notifyApprovalAddSign(ctx, instance, result.NotifyUserID)
	case result.resumed && result.NotifyUserID > 0:
		notifyApprovalAddSignAnswered(ctx, instance, result.NotifyUserID)
	}
}

// approvalTaskAction carries one locked action on one task.
type approvalTaskAction struct {
	instance      *odm_model.ApprovalInstance
	task          *odm_model.ApprovalTask
	actor         *user_model.User
	comment       string
	requestKey    string
	target        *user_model.User
	resumedUserID int64
}

func (a *approvalTaskAction) expect() odm_model.ApprovalTaskExpect {
	return odm_model.ApprovalTaskExpect{TaskID: a.task.ID, AssigneeID: a.task.AssigneeID, Status: a.task.Status, Version: a.task.AssignmentVersion}
}

func (a *approvalTaskAction) key(action string) string {
	if a.requestKey != "" {
		return a.requestKey
	}
	return fmt.Sprintf("task:%d:v%d:%s", a.task.ID, a.task.AssignmentVersion, action)
}

// decide closes the task with one status through the compare-and-set.
func (a *approvalTaskAction) decide(ctx context.Context, status string) error {
	now := time.Now()
	ok, err := odm_model.UpdateApprovalTaskIfCurrent(ctx, a.expect(), map[string]any{
		"status": status, "comment": a.comment, "decided_at": now,
	})
	if err != nil {
		return err
	}
	if !ok {
		return ErrApprovalTaskChanged
	}
	return nil
}

func (a *approvalTaskAction) record(ctx context.Context, action, detail string, fromID, toID int64) error {
	return odm_model.CreateApprovalRecord(ctx, &odm_model.ApprovalRecord{
		InstanceID:       a.instance.ID,
		TaskID:           a.task.ID,
		StepIndex:        a.task.StepIndex,
		Action:           action,
		OperatorID:       a.actor.ID,
		OperatorName:     a.actor.Name,
		Comment:          a.comment,
		Detail:           detail,
		FromUserID:       fromID,
		ToUserID:         toID,
		ActionRequestKey: a.key(action),
	})
}

// approve agrees with a normal task and advances the step when nothing of it
// is open any more.
func (a *approvalTaskAction) approve(ctx context.Context) error {
	if err := a.decide(ctx, odm_model.ApprovalTaskStatusApproved); err != nil {
		return err
	}
	// T34: approving an acknowledge step is recorded as 「知悉并确认」.
	recordAction, detail := odm_model.ApprovalActionApprove, ""
	if a.task.StepKind == odm_model.ApprovalStepKindAcknowledge {
		recordAction, detail = odm_model.ApprovalActionAcknowledge, "知悉并确认"
	}
	if err := a.record(ctx, recordAction, detail, 0, 0); err != nil {
		return err
	}
	return advanceApprovalInstance(ctx, a.instance, a.actor)
}

// giveBack returns a normal task: the whole instance is returned and every
// other open task of it is closed in the same transaction, so nobody keeps a
// task of a returned approval in the inbox.
func (a *approvalTaskAction) giveBack(ctx context.Context) error {
	if err := a.decide(ctx, odm_model.ApprovalTaskStatusReturned); err != nil {
		return err
	}
	if err := a.record(ctx, odm_model.ApprovalActionReturn, "", 0, 0); err != nil {
		return err
	}
	if err := odm_model.CloseOpenApprovalTasks(ctx, a.instance.ID, "", odm_model.ApprovalTaskStatusCancelled, "", a.task.ID); err != nil {
		return err
	}
	now := time.Now()
	a.instance.Status = odm_model.ApprovalInstanceStatusReturned
	a.instance.DecidedAt = &now
	if err := odm_model.UpdateApprovalInstanceProgress(ctx, a.instance); err != nil {
		return err
	}
	return releaseApprovalSubmission(ctx, a.instance)
}

// approvalReassignArgs is one transfer of one open task. The caller holds the
// instance lock and read the task after taking it.
type approvalReassignArgs struct {
	instance   *odm_model.ApprovalInstance
	task       *odm_model.ApprovalTask
	fromID     int64
	receiver   *user_model.User
	operator   *user_model.User
	comment    string
	detail     string
	requestKey string
	// checkLoop refuses a transfer back to anybody the task was already
	// transferred away from. The resignation handover does not set it: the
	// leaving person's work must always be able to move on.
	checkLoop bool
}

// reassignApprovalTask is the shared transfer primitive of the approver's
// own transfer and the resignation handover. It checks the role node, a
// receiver already on the step and, when asked, a loop; then it moves the
// task with a compare-and-set and writes the 「转办」 record. Refusals are
// approvalRuleError values so each caller can word them.
func reassignApprovalTask(ctx context.Context, args approvalReassignArgs) error {
	instance, task, receiver := args.instance, args.task, args.receiver
	if receiver == nil || receiver.ID <= 0 {
		return approvalRule("转办须选择接收人")
	}
	title := approvalDisplayTitle(instance)
	if receiver.ID == args.fromID {
		return approvalRule("审批「%s」不能转办给原办理人", title)
	}
	roleCode, err := approvalStepRoleCode(ctx, instance, task.StepIndex)
	if err != nil {
		return err
	}
	if roleCode != "" {
		holds, err := odm_model.UserHoldsRoleCode(ctx, receiver.ID, roleCode)
		if err != nil {
			return err
		}
		if !holds {
			return approvalRule("审批「%s」第 %d 级是角色节点，接收人未持有该角色，不能转办", title, task.StepIndex)
		}
	}
	onStep, err := db.GetEngine(ctx).
		Where("instance_id = ? AND step_index = ? AND assignee_id = ?", task.InstanceID, task.StepIndex, receiver.ID).
		Exist(new(odm_model.ApprovalTask))
	if err != nil {
		return err
	}
	if onStep {
		return approvalRule("接收人已是审批「%s」第 %d 级的审批人，不能转办", title, task.StepIndex)
	}
	if args.checkLoop {
		loop, err := odm_model.HasApprovalTransferFrom(ctx, task.ID, receiver.ID)
		if err != nil {
			return err
		}
		if loop {
			return approvalRule("该任务曾由接收人转出，不能转办回去，请选择其他人员")
		}
	}
	next := task.AssignmentVersion + 1
	ok, err := odm_model.UpdateApprovalTaskIfCurrent(ctx, odm_model.ApprovalTaskExpect{
		TaskID: task.ID, AssigneeID: args.fromID, Status: task.Status, Version: task.AssignmentVersion,
	}, map[string]any{"assignee_id": receiver.ID, "assignee_name": receiver.DisplayName(), "assignment_version": next})
	if err != nil {
		return err
	}
	if !ok {
		return approvalRule("审批「%s」在办理过程中被处理，请刷新后再操作", title)
	}
	detail := args.detail
	if detail == "" {
		from := fmt.Sprintf("#%d", args.fromID)
		if u, err := user_model.GetUserByID(ctx, args.fromID); err == nil {
			from = u.DisplayName()
		}
		detail = fmt.Sprintf("第 %d 级（%s）由 %s 转办给 %s", task.StepIndex, task.StepName, from, receiver.DisplayName())
	}
	key := args.requestKey
	if key == "" {
		key = fmt.Sprintf("task:%d:transfer:v%d", task.ID, next)
	}
	task.AssigneeID, task.AssigneeName, task.AssignmentVersion = receiver.ID, receiver.DisplayName(), next
	return odm_model.CreateApprovalRecord(ctx, &odm_model.ApprovalRecord{
		InstanceID: instance.ID, TaskID: task.ID, StepIndex: task.StepIndex,
		Action: odm_model.ApprovalActionTransfer, OperatorID: args.operator.ID, OperatorName: args.operator.Name,
		Comment: args.comment, Detail: detail, FromUserID: args.fromID, ToUserID: receiver.ID,
		ActionRequestKey: key,
	})
}

// addSign (加签) asks one more person for an opinion on a normal task
// (APR-03). The first version allows one person at a time and no nesting:
// the task waits (waiting_add_sign) until the add-sign person answers, the
// add-sign person can neither transfer nor add-sign again, and the step never
// advances while the opinion is open. The add-sign person must be active,
// allowed to sign in and not already a handler of this step.
func (a *approvalTaskAction) addSign(ctx context.Context) error {
	target := a.target
	onStep, err := db.GetEngine(ctx).
		Where("instance_id = ? AND step_index = ? AND assignee_id = ?", a.task.InstanceID, a.task.StepIndex, target.ID).
		Exist(new(odm_model.ApprovalTask))
	if err != nil {
		return err
	}
	if onStep {
		return approvalRule("%s 已是本级办理人，不能加签", target.DisplayName())
	}
	open, err := db.GetEngine(ctx).
		Where("parent_task_id = ? AND status = ?", a.task.ID, odm_model.ApprovalTaskStatusPending).
		Exist(new(odm_model.ApprovalTask))
	if err != nil {
		return err
	}
	if open {
		return ErrApprovalWaitingAddSign
	}
	ok, err := odm_model.UpdateApprovalTaskIfCurrent(ctx, a.expect(), map[string]any{
		"status": odm_model.ApprovalTaskStatusWaitingAddSign, "assignment_version": a.task.AssignmentVersion + 1,
	})
	if err != nil {
		return err
	}
	if !ok {
		return ErrApprovalTaskChanged
	}
	if err := odm_model.CreateApprovalTask(ctx, &odm_model.ApprovalTask{
		InstanceID:   a.task.InstanceID,
		StepIndex:    a.task.StepIndex,
		StepName:     a.task.StepName,
		AssigneeID:   target.ID,
		AssigneeName: target.DisplayName(),
		Status:       odm_model.ApprovalTaskStatusPending,
		TaskKind:     odm_model.ApprovalTaskKindAddSign,
		ParentTaskID: a.task.ID,
	}); err != nil {
		return err
	}
	detail := fmt.Sprintf("第 %d 级（%s）请 %s 给出加签意见", a.task.StepIndex, a.task.StepName, target.DisplayName())
	return a.record(ctx, odm_model.ApprovalActionAddSign, detail, a.actor.ID, target.ID)
}

// answerAddSign records the add-sign person's agree or disagree and hands the
// task back to the approver who asked, who then approves or returns. A
// disagree never returns the instance by itself.
func (a *approvalTaskAction) answerAddSign(ctx context.Context, agree bool) error {
	parent, err := odm_model.GetApprovalTaskByID(ctx, a.task.ParentTaskID)
	if err != nil {
		return err
	}
	if parent.InstanceID != a.task.InstanceID || parent.Status != odm_model.ApprovalTaskStatusWaitingAddSign {
		return ErrApprovalTaskChanged
	}
	status, action, verdict := odm_model.ApprovalTaskStatusApproved, odm_model.ApprovalActionAddSignAgree, "同意"
	if !agree {
		status, action, verdict = odm_model.ApprovalTaskStatusReturned, odm_model.ApprovalActionAddSignDisagree, "不同意"
	}
	if err := a.decide(ctx, status); err != nil {
		return err
	}
	ok, err := odm_model.UpdateApprovalTaskIfCurrent(ctx, odm_model.ApprovalTaskExpect{
		TaskID: parent.ID, AssigneeID: parent.AssigneeID, Status: parent.Status, Version: parent.AssignmentVersion,
	}, map[string]any{"status": odm_model.ApprovalTaskStatusPending, "assignment_version": parent.AssignmentVersion + 1})
	if err != nil {
		return err
	}
	if !ok {
		return ErrApprovalTaskChanged
	}
	a.resumedUserID = parent.AssigneeID
	detail := fmt.Sprintf("加签意见：%s，已交回 %s 继续审批", verdict, parent.AssigneeName)
	return a.record(ctx, action, detail, a.actor.ID, parent.AssigneeID)
}

// ApprovalAllowedActions lists what one account may do on one task right now
// (allowed_actions). The page renders only these buttons; ExecuteApprovalAction
// checks the same rules again under the lock.
func ApprovalAllowedActions(instance *odm_model.ApprovalInstance, task *odm_model.ApprovalTask, actorID int64) []string {
	if instance == nil || task == nil || actorID <= 0 || task.AssigneeID != actorID {
		return nil
	}
	if instance.Status != odm_model.ApprovalInstanceStatusPending || instance.CurrentStep != task.StepIndex ||
		task.InstanceID != instance.ID || task.Status != odm_model.ApprovalTaskStatusPending {
		return nil
	}
	if task.TaskKind == odm_model.ApprovalTaskKindAddSign {
		return []string{ApprovalUserActionApprove, ApprovalUserActionReturn}
	}
	// T34: a lead review has no user transfer or add-sign; its team
	// acknowledge step only offers 「知悉并确认」.
	if instance.FlowKind == odm_model.ApprovalFlowKindLeadReview {
		if task.StepKind == odm_model.ApprovalStepKindAcknowledge {
			return []string{ApprovalUserActionApprove}
		}
		return []string{ApprovalUserActionApprove, ApprovalUserActionReturn}
	}
	return []string{ApprovalUserActionApprove, ApprovalUserActionReturn, ApprovalUserActionTransfer, ApprovalUserActionAddSign}
}

// ApprovalCurrentTaskOf picks the task of one account the detail page acts on:
// its open task of the current step, a pending one before one waiting for an
// add-sign opinion. It returns nil when the account has nothing open.
func ApprovalCurrentTaskOf(instance *odm_model.ApprovalInstance, tasks []*odm_model.ApprovalTask, actorID int64) *odm_model.ApprovalTask {
	if instance == nil || actorID <= 0 || instance.Status != odm_model.ApprovalInstanceStatusPending {
		return nil
	}
	var waiting *odm_model.ApprovalTask
	for _, task := range tasks {
		if task.AssigneeID != actorID || task.StepIndex != instance.CurrentStep {
			continue
		}
		switch task.Status {
		case odm_model.ApprovalTaskStatusPending:
			return task
		case odm_model.ApprovalTaskStatusWaitingAddSign:
			if waiting == nil {
				waiting = task
			}
		}
	}
	return waiting
}
