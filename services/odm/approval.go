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

	"gitea.dev/modules/log"
)

// ApprovalCreateRequest describes one business create that may run through the
// approval flow. Store writes the business row inside the caller's transaction;
// it receives pending=true while an approval instance is created, so the row is
// stored with is_approved=false and without any post-approval side effect.
type ApprovalCreateRequest struct {
	BusinessType string
	Title        string
	Initiator    *user_model.User
	TraceID      string
	// SubmitToken comes from the rendered form and makes a double submit a
	// single instance. It is never trusted as an approval.
	SubmitToken      string
	ParentInstanceID int64
	Store            func(ctx context.Context, pending bool) (businessID int64, title string, err error)
	// AfterCreate runs in the same transaction after the business row, its
	// approval instance (when a flow is enabled) and the create record are
	// written. Work that reads the new row through the data scope, such as
	// generating a requirement's action items (T07), belongs here: a pending
	// row is only visible to its initiator once the instance exists.
	AfterCreate func(ctx context.Context, businessID int64, pending bool) error
	// RequireFlow refuses the create when the object has no enabled flow,
	// instead of storing an effective row at once. Only requirements set it
	// (basic requirement review, PRD §26.7); other objects keep the previous
	// behaviour.
	RequireFlow bool
}

// ErrRequirementReviewFlowMissing is returned when a requirement is created
// while the requirement object has no enabled review flow.
var ErrRequirementReviewFlowMissing = errors.New("工作事项未配置可用的评审流程，请联系管理员在「审批流程」中启用工作事项评审后再登记")

// ApprovalCreateResult reports what the create actually did. Pending means the
// row exists but is not approved and is invisible outside the approval pages.
type ApprovalCreateResult struct {
	BusinessID int64
	InstanceID int64
	IsApproved bool
	Pending    bool
	Duplicate  bool
	TraceID    string
}

// ApprovalDecisionInput is one approve or return action.
type ApprovalDecisionInput struct {
	TaskID  int64
	Comment string
	Actor   *user_model.User
	TraceID string
}

func nowUnixNano() int64 { return time.Now().UnixNano() }

func requireApprovalActor(actor *user_model.User) error {
	if actor == nil || actor.ID <= 0 {
		return errors.New("需要登录后才能操作审批")
	}
	return nil
}

type approvalSubmitTokenKey struct{}

// WithApprovalSubmitToken carries the rendered form token for create paths
// whose service signature has no room for it (a task built from a form model,
// for example). An explicit request field always wins.
func WithApprovalSubmitToken(ctx context.Context, token string) context.Context {
	token = strings.TrimSpace(token)
	if token == "" {
		return ctx
	}
	return context.WithValue(ctx, approvalSubmitTokenKey{}, token)
}

func approvalSubmitTokenOf(ctx context.Context) string {
	token, _ := ctx.Value(approvalSubmitTokenKey{}).(string)
	return token
}

// approvalInitiatorOf loads the user that performs a create, for the create
// paths that only carry a user id. An approval instance always needs a real
// user, and a missing one must fail instead of falling back to auto approval.
func approvalInitiatorOf(ctx context.Context, userID int64) (*user_model.User, error) {
	if userID <= 0 {
		return nil, errors.New("当前用户无效")
	}
	user, err := user_model.GetUserByID(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("查找当前用户失败: %w", err)
	}
	return user, nil
}

// guardNoApprovalFlow keeps a create path that is not wired to the approval
// service from silently storing an approved row while a flow is enabled.
func guardNoApprovalFlow(ctx context.Context, objectCode string) error {
	flow, err := odm_model.GetEnabledApprovalDefinition(ctx, objectCode)
	if err != nil {
		return err
	}
	if flow != nil {
		return fmt.Errorf("该业务对象已启用审批流程，创建必须经过审批")
	}
	return nil
}

// CreateBusinessWithApproval stores one business record and, when the object has
// an enabled approval flow, creates the approval instance in the same
// transaction. A business object without a flow keeps the previous behaviour.
func CreateBusinessWithApproval(ctx context.Context, req ApprovalCreateRequest) (*ApprovalCreateResult, error) {
	if err := requireApprovalActor(req.Initiator); err != nil {
		return nil, err
	}
	if req.SubmitToken == "" {
		req.SubmitToken = approvalSubmitTokenOf(ctx)
	}
	if req.Store == nil {
		return nil, errors.New("缺少业务对象写入实现")
	}
	businessType := strings.TrimSpace(req.BusinessType)
	def, ok := BusinessObjectDefinitionByCode(businessType)
	if !ok {
		return nil, fmt.Errorf("业务对象 %s 未注册", businessType)
	}

	traceID := req.TraceID
	if traceID == "" {
		traceID = NewApprovalTraceID()
	}

	flow, err := odm_model.GetEnabledApprovalDefinition(ctx, businessType)
	if err != nil {
		return nil, err
	}
	if flow == nil && req.RequireFlow {
		// Nothing is written: the record must go through review.
		return nil, ErrRequirementReviewFlowMissing
	}
	if flow == nil {
		// No active flow: the create keeps its previous behaviour, but the change
		// record is still written in the same transaction as the business row.
		var businessID int64
		err := db.WithTx(ctx, func(ctx context.Context) error {
			id, _, err := req.Store(ctx, false)
			if err != nil {
				return err
			}
			businessID = id
			if err := recordBusinessCreate(ctx, businessType, id, req.Initiator, traceID); err != nil {
				return err
			}
			if req.AfterCreate != nil {
				return req.AfterCreate(ctx, id, false)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return &ApprovalCreateResult{BusinessID: businessID, IsApproved: true, TraceID: traceID}, nil
	}
	if !def.SupportsApproval {
		return nil, ErrApprovalObjectNotSupported
	}

	result := &ApprovalCreateResult{Pending: true, TraceID: traceID}
	submitKey := BuildApprovalSubmitKey(businessType, req.SubmitToken)
	if submitKey == "" {
		submitKey = fmt.Sprintf("%s:auto:%s", businessType, NewApprovalTraceID())
	}

	err = db.WithTx(ctx, func(ctx context.Context) error {
		businessID, title, err := req.Store(ctx, true)
		if err != nil {
			return err
		}
		result.BusinessID = businessID
		if title == "" {
			title = req.Title
		}

		instance, err := createApprovalInstance(ctx, createApprovalInstanceArgs{
			flow:             flow,
			businessType:     businessType,
			businessID:       businessID,
			businessTitle:    title,
			initiator:        req.Initiator,
			traceID:          traceID,
			submitKey:        submitKey,
			parentInstanceID: req.ParentInstanceID,
		})
		if err != nil {
			return err
		}
		result.InstanceID = instance.ID
		result.IsApproved = false
		if err := recordBusinessCreate(ctx, businessType, businessID, req.Initiator, traceID); err != nil {
			return err
		}
		if req.AfterCreate != nil {
			if err := req.AfterCreate(ctx, businessID, true); err != nil {
				return err
			}
		}
		// The snapshot is taken last, so it holds the sub records AfterCreate
		// writes (leads, BOM lines, generated action items).
		return captureApprovalBusinessSnapshot(ctx, instance)
	})
	if err != nil {
		if existing, dupErr := existingApprovalInstance(ctx, submitKey); dupErr == nil && existing != nil {
			return &ApprovalCreateResult{
				BusinessID: existing.BusinessID,
				InstanceID: existing.ID,
				Pending:    existing.Status == odm_model.ApprovalInstanceStatusPending,
				IsApproved: existing.Status == odm_model.ApprovalInstanceStatusApproved,
				Duplicate:  true,
				TraceID:    existing.TraceID,
			}, nil
		}
		return nil, err
	}

	notifyApprovalPending(ctx, result.InstanceID)
	return result, nil
}

// SubmitExistingBusinessForApproval resubmits a returned record. The business
// row is untouched; only a new instance is created and linked to the returned one.
func SubmitExistingBusinessForApproval(ctx context.Context, actor *user_model.User, businessType string, businessID int64, title, traceID, submitToken string, parentInstanceID int64) (*ApprovalCreateResult, error) {
	if err := requireApprovalActor(actor); err != nil {
		return nil, err
	}
	def, ok := BusinessObjectDefinitionByCode(businessType)
	if !ok || !def.SupportsApproval {
		return nil, ErrApprovalObjectNotSupported
	}
	if businessID <= 0 {
		return nil, errors.New("业务记录不正确")
	}
	flow, err := odm_model.GetEnabledApprovalDefinition(ctx, businessType)
	if err != nil {
		return nil, err
	}
	if flow == nil {
		return nil, errors.New("该业务对象当前没有启用审批流程，无需重新提交")
	}
	parent, err := odm_model.GetApprovalInstanceByID(ctx, parentInstanceID)
	if err != nil {
		return nil, errors.New("请从被退回或已撤回的审批重新提交")
	}
	if parent.BusinessType != businessType || parent.BusinessID != businessID {
		return nil, errors.New("重新提交必须关联同一条业务记录的原审批")
	}
	if parent.InitiatedBy != actor.ID {
		return nil, errors.New("只有原提交人可以重新提交审批")
	}
	if parent.Status != odm_model.ApprovalInstanceStatusReturned && parent.Status != odm_model.ApprovalInstanceStatusCancelled {
		return nil, errors.New("只有被退回或已撤回的审批可以重新提交")
	}
	if pending, err := odm_model.GetPendingApprovalInstanceByBusiness(ctx, businessType, businessID); err != nil {
		return nil, err
	} else if pending != nil {
		return nil, errors.New("该记录已在审批中，请等待审批结果")
	}

	if traceID == "" {
		traceID = NewApprovalTraceID()
	}
	submitKey := BuildApprovalSubmitKey(businessType, submitToken)
	if submitKey == "" {
		submitKey = fmt.Sprintf("%s:auto:%s", businessType, NewApprovalTraceID())
	}

	result := &ApprovalCreateResult{BusinessID: businessID, Pending: true, TraceID: traceID}
	err = db.WithTx(ctx, func(ctx context.Context) error {
		instance, err := createApprovalInstance(ctx, createApprovalInstanceArgs{
			flow:             flow,
			businessType:     businessType,
			businessID:       businessID,
			businessTitle:    title,
			initiator:        actor,
			traceID:          traceID,
			submitKey:        submitKey,
			parentInstanceID: parentInstanceID,
		})
		if err != nil {
			return err
		}
		result.InstanceID = instance.ID
		// A resubmit freezes the record as it is now, after the edits made
		// while it was returned.
		return captureApprovalBusinessSnapshot(ctx, instance)
	})
	if err != nil {
		return nil, err
	}
	notifyApprovalPending(ctx, result.InstanceID)
	return result, nil
}

// WithdrawApproval lets the initiator cancel a running create-approval
// instance (T13). The business row stays unapproved and editable; pending
// assignee tasks are closed so they leave the inbox; the instance is kept
// for history and can be resubmitted as a new round.
func WithdrawApproval(ctx context.Context, actor *user_model.User, instanceID int64, comment string) (*odm_model.ApprovalInstance, error) {
	if err := requireApprovalActor(actor); err != nil {
		return nil, err
	}
	comment = strings.TrimSpace(comment)
	if len([]rune(comment)) > 500 {
		return nil, errors.New("撤回说明最多 500 字")
	}
	var instance *odm_model.ApprovalInstance
	err := db.WithTx(ctx, func(ctx context.Context) error {
		locked, err := odm_model.LockApprovalInstance(ctx, instanceID)
		if err != nil {
			return err
		}
		if locked.InitiatedBy != actor.ID {
			return errors.New("只有原提交人可以撤回审批")
		}
		if locked.Status != odm_model.ApprovalInstanceStatusPending {
			return ErrApprovalInstanceFinished
		}
		instance = locked
		now := time.Now()
		tasks, err := odm_model.ListApprovalTasksByInstance(ctx, locked.ID)
		if err != nil {
			return err
		}
		for _, task := range tasks {
			if task.Status != odm_model.ApprovalTaskStatusPending {
				continue
			}
			if _, err := odm_model.DecideApprovalTask(ctx, task.ID, odm_model.ApprovalTaskStatusCancelled, comment); err != nil {
				return err
			}
		}
		if err := odm_model.CreateApprovalRecord(ctx, &odm_model.ApprovalRecord{
			InstanceID:       locked.ID,
			StepIndex:        locked.CurrentStep,
			Action:           odm_model.ApprovalActionWithdraw,
			OperatorID:       actor.ID,
			OperatorName:     actor.Name,
			Comment:          comment,
			Detail:           "发起人撤回",
			ActionRequestKey: approvalSystemEventKey(locked.ID, locked.CurrentStep, "withdraw"),
		}); err != nil {
			return err
		}
		locked.Status = odm_model.ApprovalInstanceStatusCancelled
		locked.DecidedAt = &now
		if err := odm_model.UpdateApprovalInstanceProgress(ctx, locked); err != nil {
			return err
		}
		return releaseApprovalSubmission(ctx, locked)
	})
	if err != nil {
		return nil, err
	}
	return instance, nil
}

type createApprovalInstanceArgs struct {
	flow             *odm_model.ApprovalDefinition
	businessType     string
	businessID       int64
	businessTitle    string
	initiator        *user_model.User
	traceID          string
	submitKey        string
	parentInstanceID int64
}

// createApprovalInstance freezes the approvers and creates the instance with the
// tasks of the first step. It must be called inside the business transaction.
func createApprovalInstance(ctx context.Context, args createApprovalInstanceArgs) (*odm_model.ApprovalInstance, error) {
	spec, err := ParseApprovalFlowSpec(args.flow.DefinitionJSON)
	if err != nil {
		return nil, err
	}
	steps, err := BuildApprovalSnapshot(ctx, spec, args.businessType, args.initiator.ID, args.businessID)
	if err != nil {
		return nil, err
	}
	rawSnapshot, err := encodeApprovalSnapshot(steps)
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(args.businessTitle)
	if len([]rune(title)) > 250 {
		title = string([]rune(title)[:250])
	}

	instance := &odm_model.ApprovalInstance{
		BusinessType:      args.businessType,
		BusinessID:        args.businessID,
		BusinessTitle:     title,
		DefinitionID:      args.flow.ID,
		DefinitionVersion: args.flow.Version,
		ApproverSnapshot:  rawSnapshot,
		Status:            odm_model.ApprovalInstanceStatusPending,
		CurrentStep:       1,
		UniqueKey:         args.submitKey,
		ParentInstanceID:  args.parentInstanceID,
		InitiatedBy:       args.initiator.ID,
		TraceID:           args.traceID,
		ExecutionStatus:   odm_model.ApprovalExecutionPending,
	}
	if err := odm_model.CreateApprovalInstance(ctx, instance); err != nil {
		return nil, err
	}
	if err := createApprovalStepTasks(ctx, instance, steps, 1); err != nil {
		return nil, err
	}
	if err := odm_model.CreateApprovalRecord(ctx, &odm_model.ApprovalRecord{
		InstanceID:       instance.ID,
		StepIndex:        1,
		Action:           odm_model.ApprovalActionSubmit,
		OperatorID:       args.initiator.ID,
		OperatorName:     args.initiator.Name,
		Detail:           fmt.Sprintf("提交审批，共 %d 级", len(steps)),
		ActionRequestKey: approvalSystemEventKey(instance.ID, 1, "submit"),
	}); err != nil {
		return nil, err
	}
	return instance, nil
}

// createApprovalStepTasks inserts every assignee of one step from the snapshot.
func createApprovalStepTasks(ctx context.Context, instance *odm_model.ApprovalInstance, steps []ApprovalStepSnapshot, stepIndex int) error {
	var step *ApprovalStepSnapshot
	for i := range steps {
		if steps[i].StepIndex == stepIndex {
			step = &steps[i]
			break
		}
	}
	if step == nil {
		return fmt.Errorf("审批流程缺少第 %d 级节点", stepIndex)
	}
	if len(step.Assignees) == 0 {
		return fmt.Errorf("第 %d 级审批没有审批人", stepIndex)
	}
	tasks := make([]*odm_model.ApprovalTask, 0, len(step.Assignees))
	seen := make(map[int64]struct{}, len(step.Assignees))
	for _, assignee := range step.Assignees {
		if _, ok := seen[assignee.UserID]; ok {
			continue
		}
		seen[assignee.UserID] = struct{}{}
		tasks = append(tasks, &odm_model.ApprovalTask{
			InstanceID:   instance.ID,
			StepIndex:    stepIndex,
			StepName:     step.StepName,
			AssigneeID:   assignee.UserID,
			AssigneeName: assignee.UserName,
			Status:       odm_model.ApprovalTaskStatusPending,
		})
	}
	return odm_model.CreateApprovalTasks(ctx, tasks)
}

// existingApprovalInstance looks up the instance of a concurrent submit. A
// missing row is not an error: it only means the failure had another cause.
func existingApprovalInstance(ctx context.Context, key string) (*odm_model.ApprovalInstance, error) {
	if key == "" {
		return nil, nil
	}
	item, err := odm_model.GetApprovalInstanceByUniqueKey(ctx, key)
	if err != nil {
		return nil, err
	}
	return item, nil
}

// DecideApprovalTask records one approver decision: approve advances the flow
// once every assignee of the step approved, return ends the instance at once.
func DecideApprovalTask(ctx context.Context, input ApprovalDecisionInput, approve bool) (*odm_model.ApprovalInstance, error) {
	if err := requireApprovalActor(input.Actor); err != nil {
		return nil, err
	}
	task, err := odm_model.GetApprovalTaskByID(ctx, input.TaskID)
	if err != nil {
		return nil, err
	}
	if task.AssigneeID != input.Actor.ID {
		return nil, ErrApprovalNotAssignee
	}
	comment := strings.TrimSpace(input.Comment)
	if !approve && comment == "" {
		return nil, ErrApprovalCommentRequired
	}
	if len([]rune(comment)) > 500 {
		return nil, errors.New("审批意见最多 500 字")
	}

	var instance *odm_model.ApprovalInstance
	err = db.WithTx(ctx, func(ctx context.Context) error {
		locked, err := odm_model.LockApprovalInstance(ctx, task.InstanceID)
		if err != nil {
			return err
		}
		instance = locked
		if locked.Status != odm_model.ApprovalInstanceStatusPending {
			return ErrApprovalInstanceFinished
		}
		if locked.CurrentStep != task.StepIndex {
			return ErrApprovalStepChanged
		}
		status := odm_model.ApprovalTaskStatusApproved
		action := odm_model.ApprovalActionApprove
		if !approve {
			status = odm_model.ApprovalTaskStatusReturned
			action = odm_model.ApprovalActionReturn
		}
		decided, err := odm_model.DecideApprovalTask(ctx, task.ID, status, comment)
		if err != nil {
			return err
		}
		if !decided {
			// A second click on the same button: the first one already decided.
			return nil
		}
		if err := odm_model.CreateApprovalRecord(ctx, &odm_model.ApprovalRecord{
			InstanceID:       locked.ID,
			TaskID:           task.ID,
			StepIndex:        task.StepIndex,
			Action:           action,
			OperatorID:       input.Actor.ID,
			OperatorName:     input.Actor.Name,
			Comment:          comment,
			ActionRequestKey: fmt.Sprintf("task:%d:%s", task.ID, action),
		}); err != nil {
			return err
		}
		return advanceApprovalInstance(ctx, locked, approve, input)
	})
	if err != nil {
		return nil, err
	}
	afterApprovalDecision(ctx, instance)
	return instance, nil
}

// advanceApprovalInstance moves the instance to the next step or finishes it.
// The caller holds the instance row lock.
func advanceApprovalInstance(ctx context.Context, instance *odm_model.ApprovalInstance, approve bool, input ApprovalDecisionInput) error {
	now := time.Now()
	if !approve {
		instance.Status = odm_model.ApprovalInstanceStatusReturned
		instance.DecidedAt = &now
		if err := odm_model.UpdateApprovalInstanceProgress(ctx, instance); err != nil {
			return err
		}
		return releaseApprovalSubmission(ctx, instance)
	}

	pending, err := odm_model.CountPendingApprovalTasks(ctx, instance.ID, instance.CurrentStep)
	if err != nil {
		return err
	}
	if pending > 0 {
		return nil
	}

	steps, err := DecodeApprovalSnapshot(instance.ApproverSnapshot)
	if err != nil {
		return err
	}
	if instance.CurrentStep < len(steps) {
		instance.CurrentStep++
		if err := odm_model.UpdateApprovalInstanceProgress(ctx, instance); err != nil {
			return err
		}
		if err := createApprovalStepTasks(ctx, instance, steps, instance.CurrentStep); err != nil {
			return err
		}
		return odm_model.CreateApprovalRecord(ctx, &odm_model.ApprovalRecord{
			InstanceID:       instance.ID,
			StepIndex:        instance.CurrentStep,
			Action:           odm_model.ApprovalActionSubmit,
			OperatorID:       input.Actor.ID,
			OperatorName:     input.Actor.Name,
			Detail:           fmt.Sprintf("进入第 %d 级审批", instance.CurrentStep),
			ActionRequestKey: approvalSystemEventKey(instance.ID, instance.CurrentStep, "enter"),
		})
	}

	instance.Status = odm_model.ApprovalInstanceStatusApproved
	instance.DecidedAt = &now
	instance.ExecutionStatus = odm_model.ApprovalExecutionPending
	if err := odm_model.UpdateApprovalInstanceProgress(ctx, instance); err != nil {
		return err
	}
	return markBusinessRecordApproved(ctx, instance.BusinessType, instance.BusinessID, input.Actor.ID, instance.TraceID)
}

// AdminApproveApproval lets an administrator approve a running instance without
// owning the task. It is the only bypass and it is always recorded.
func AdminApproveApproval(ctx context.Context, actor *user_model.User, instanceID int64, comment, traceID string) (*odm_model.ApprovalInstance, error) {
	return adminDecideApproval(ctx, actor, instanceID, comment, true)
}

// AdminReturnApproval lets an administrator return a running instance.
func AdminReturnApproval(ctx context.Context, actor *user_model.User, instanceID int64, comment, traceID string) (*odm_model.ApprovalInstance, error) {
	return adminDecideApproval(ctx, actor, instanceID, comment, false)
}

func adminDecideApproval(ctx context.Context, actor *user_model.User, instanceID int64, comment string, approve bool) (*odm_model.ApprovalInstance, error) {
	if err := requireApprovalActor(actor); err != nil {
		return nil, err
	}
	comment = strings.TrimSpace(comment)
	if comment == "" {
		return nil, ErrApprovalCommentRequired
	}
	var instance *odm_model.ApprovalInstance
	err := db.WithTx(ctx, func(ctx context.Context) error {
		locked, err := odm_model.LockApprovalInstance(ctx, instanceID)
		if err != nil {
			return err
		}
		instance = locked
		if locked.Status != odm_model.ApprovalInstanceStatusPending {
			return ErrApprovalInstanceFinished
		}
		now := time.Now()
		action := odm_model.ApprovalActionAdminApprove
		status := odm_model.ApprovalTaskStatusApproved
		if !approve {
			action = odm_model.ApprovalActionAdminReturn
			status = odm_model.ApprovalTaskStatusReturned
		}
		// Every task of the running step is closed by the administrator, so the
		// step never stays half decided.
		tasks, err := odm_model.ListApprovalTasksByInstance(ctx, locked.ID)
		if err != nil {
			return err
		}
		for _, task := range tasks {
			if task.Status != odm_model.ApprovalTaskStatusPending {
				continue
			}
			if _, err := odm_model.DecideApprovalTask(ctx, task.ID, status, comment); err != nil {
				return err
			}
		}
		if err := odm_model.CreateApprovalRecord(ctx, &odm_model.ApprovalRecord{
			InstanceID:       locked.ID,
			StepIndex:        locked.CurrentStep,
			Action:           action,
			OperatorID:       actor.ID,
			OperatorName:     actor.Name,
			Comment:          comment,
			Detail:           "管理员操作",
			ActionRequestKey: approvalSystemEventKey(locked.ID, locked.CurrentStep, action),
		}); err != nil {
			return err
		}
		if !approve {
			locked.Status = odm_model.ApprovalInstanceStatusReturned
			locked.DecidedAt = &now
			if err := odm_model.UpdateApprovalInstanceProgress(ctx, locked); err != nil {
				return err
			}
			return releaseApprovalSubmission(ctx, locked)
		}
		steps, err := DecodeApprovalSnapshot(locked.ApproverSnapshot)
		if err != nil {
			return err
		}
		if locked.CurrentStep < len(steps) {
			locked.CurrentStep++
			if err := odm_model.UpdateApprovalInstanceProgress(ctx, locked); err != nil {
				return err
			}
			return createApprovalStepTasks(ctx, locked, steps, locked.CurrentStep)
		}
		locked.Status = odm_model.ApprovalInstanceStatusApproved
		locked.DecidedAt = &now
		locked.ExecutionStatus = odm_model.ApprovalExecutionPending
		if err := odm_model.UpdateApprovalInstanceProgress(ctx, locked); err != nil {
			return err
		}
		return markBusinessRecordApproved(ctx, locked.BusinessType, locked.BusinessID, actor.ID, locked.TraceID)
	})
	if err != nil {
		return nil, err
	}
	afterApprovalDecision(ctx, instance)
	return instance, nil
}

// afterApprovalDecision runs the post-commit work: notification and, once
// approved, the business initialisation. Neither may roll back the decision.
func afterApprovalDecision(ctx context.Context, instance *odm_model.ApprovalInstance) {
	if instance == nil {
		return
	}
	switch instance.Status {
	case odm_model.ApprovalInstanceStatusPending:
		notifyApprovalPending(ctx, instance.ID)
	case odm_model.ApprovalInstanceStatusReturned:
		notifyApprovalResult(ctx, instance)
	default:
		if err := RunApprovalFinalizer(ctx, instance); err != nil {
			log.Warn("Approval %d finalize failed: %v", instance.ID, err)
		}
		notifyApprovalResult(ctx, instance)
		if instance.Status == odm_model.ApprovalInstanceStatusApproved {
			switch instance.BusinessType {
			case "lead":
				lead, err := odm_model.GetLeadByID(ctx, instance.BusinessID)
				if err == nil {
					syncProductGitAccessAfterChange(ctx, lead.ProductID)
				} else {
					log.Error("Load approved lead %d for product Git sync: %v", instance.BusinessID, err)
				}
			case "project":
				SyncOpportunityProductGitAccess(ctx, instance.BusinessID)
			}
		}
		// A requirement that took effect recorded a T05 event in the decision
		// transaction; deliver it now that the decision is committed.
		KickBusinessEventDispatch()
	}
}

// RetryApprovalExecution re-runs the post-approval initialisation of a failed
// instance. It is only reachable from the admin page.
func RetryApprovalExecution(ctx context.Context, actor *user_model.User, instanceID int64) error {
	if err := requireApprovalActor(actor); err != nil {
		return err
	}
	instance, err := odm_model.GetApprovalInstanceByID(ctx, instanceID)
	if err != nil {
		return err
	}
	if instance.Status != odm_model.ApprovalInstanceStatusApproved {
		return errors.New("只有审批通过的实例可以重试执行")
	}
	if instance.ExecutionStatus == odm_model.ApprovalExecutionSucceeded {
		return errors.New("该审批的后置操作已执行完成")
	}
	if err := RunApprovalFinalizer(ctx, instance); err != nil {
		return err
	}
	notifyApprovalResult(ctx, instance)
	return nil
}

// RetryFailedApprovalExecutions re-runs the post-approval initialisation of
// failed instances without a human actor. It is called by the maintenance job;
// a single failure is logged and does not stop the remaining retries.
func RetryFailedApprovalExecutions(ctx context.Context, limit int) (int, error) {
	items, err := odm_model.ListFailedApprovalExecutions(ctx, limit)
	if err != nil {
		return 0, err
	}
	retried := 0
	for _, item := range items {
		if err := RunApprovalFinalizer(ctx, item); err != nil {
			log.Warn("Approval %d execution retry failed: %v", item.ID, err)
			continue
		}
		retried++
	}
	return retried, nil
}

// GetApprovalInstanceForUser loads an instance only for its initiator or one of
// its approvers. Any other caller gets an error, so a detail page never leaks a
// business title across users.
func GetApprovalInstanceForUser(ctx context.Context, doer *user_model.User, instanceID int64) (*odm_model.ApprovalInstance, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, errors.New("需要登录后才能查看审批")
	}
	if instanceID <= 0 {
		return nil, errors.New("审批不存在")
	}
	instance, err := odm_model.GetApprovalInstanceByID(ctx, instanceID)
	if err != nil {
		return nil, err
	}
	if instance.InitiatedBy == doer.ID {
		return instance, nil
	}
	tasks, err := odm_model.ListApprovalTasksByInstance(ctx, instance.ID)
	if err != nil {
		return nil, err
	}
	for _, task := range tasks {
		if task.AssigneeID == doer.ID {
			return instance, nil
		}
	}
	return nil, errors.New("无权查看该审批")
}

// ApprovalPendingCount returns the number of running tasks of one account. The
// menu badge uses it and must never fail a page render.
func ApprovalPendingCount(ctx context.Context, userID int64) int64 {
	count, err := odm_model.CountApprovalTasksForUser(ctx, userID)
	if err != nil {
		log.Error("Count approval tasks for user %d failed: %v", userID, err)
		return 0
	}
	return count
}
