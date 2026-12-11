// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// ApprovalStepLimit bounds one flow so a mis-typed flow can not create an
// unbounded number of tasks.
const ApprovalStepLimit = 20

// Approver types are declared with the model, so the stored snapshot, the
// resolver and the flow editor all speak the same vocabulary.
const (
	ApprovalApproverTypeUser           = odm_model.ApprovalApproverTypeUser
	ApprovalApproverTypeRole           = odm_model.ApprovalApproverTypeRole
	ApprovalApproverTypeDepartmentHead = odm_model.ApprovalApproverTypeDepartmentHead
	ApprovalApproverTypeSupervisor     = odm_model.ApprovalApproverTypeSupervisor
	ApprovalApproverTypeDepartmentRole = odm_model.ApprovalApproverTypeDepartmentRole
	ApprovalApproverTypeBusinessOwner  = odm_model.ApprovalApproverTypeBusinessOwner
)

// ApprovalApproverSpec declares who approves one step. The type is the only
// discriminated field; unrelated fields stay empty.
type ApprovalApproverSpec struct {
	// Type is one of user / role / department_manager / initiator_manager /
	// department_role / business_owner.
	Type     string  `json:"type"`
	UserIDs  []int64 `json:"user_ids,omitempty"`
	RoleCode string  `json:"role_code,omitempty"`
}

// ApprovalStepSpec is one sequential step of a flow.
type ApprovalStepSpec struct {
	Name     string               `json:"name"`
	Approver ApprovalApproverSpec `json:"approver"`
}

// ApprovalFlowSpec is the stored definition document.
type ApprovalFlowSpec struct {
	Steps []ApprovalStepSpec `json:"steps"`
}

// ApprovalAssignee is one resolved approver inside the frozen snapshot.
type ApprovalAssignee struct {
	UserID   int64  `json:"user_id"`
	UserName string `json:"user_name"`
}

// ApprovalStepSnapshot is one step with the approvers resolved at submit time.
type ApprovalStepSnapshot struct {
	StepIndex int                `json:"step_index"`
	StepName  string             `json:"step_name"`
	Assignees []ApprovalAssignee `json:"assignees"`
	// Kind is acknowledge or approve on a code-generated step (T34); empty
	// on definition-based steps.
	Kind string `json:"kind,omitempty"`
}

var (
	// ErrApprovalObjectNotSupported rejects a flow for an object whose create
	// action does not run through the approval service.
	ErrApprovalObjectNotSupported = errors.New("该业务对象不支持创建审批")
	// ErrApprovalNotAssignee is returned when a user decides a task assigned to
	// somebody else.
	ErrApprovalNotAssignee = errors.New("这条审批任务不属于你")
	// ErrApprovalInstanceFinished is returned for a decision on a finished instance.
	ErrApprovalInstanceFinished = errors.New("该审批已结束")
	// ErrApprovalCommentRequired is returned when a return has no reason.
	ErrApprovalCommentRequired = errors.New("退回必须填写原因")
	// ErrApprovalStepChanged is returned when a task of an earlier step is used.
	ErrApprovalStepChanged = errors.New("该步骤已处理完毕")
	// ErrApprovalTaskChanged is returned when the task was transferred, sent
	// for an add-sign opinion or decided after the page was rendered.
	ErrApprovalTaskChanged = errors.New("该审批任务已被转办、加签或处理，请刷新页面后再操作")
	// ErrApprovalWaitingAddSign is returned while the task waits for the
	// add-sign opinion it asked for.
	ErrApprovalWaitingAddSign = errors.New("该审批任务正在等待加签意见，收到意见后才能继续办理")
	// ErrApprovalUnknownAction rejects an action outside the fixed list.
	ErrApprovalUnknownAction = errors.New("不支持的审批操作")
	// ErrApprovalTransferReasonRequired and ErrApprovalAddSignReasonRequired
	// are returned when a transfer or an add-sign has no reason.
	ErrApprovalTransferReasonRequired = errors.New("转办必须填写原因")
	ErrApprovalAddSignReasonRequired  = errors.New("加签必须填写原因")
	// ErrApprovalCommentTooLong caps every approval opinion and reason.
	ErrApprovalCommentTooLong = errors.New("审批意见最多 500 字")
	// ErrApprovalRequestReused is returned when one request id is sent again
	// for a different task or action.
	ErrApprovalRequestReused = errors.New("该提交已用于其他审批操作，请刷新页面后再操作")
)

// ParseApprovalFlowSpec decodes and checks the stored document structure.
func ParseApprovalFlowSpec(raw string) (*ApprovalFlowSpec, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("审批流程没有配置节点")
	}
	spec := new(ApprovalFlowSpec)
	if err := json.Unmarshal([]byte(raw), spec); err != nil {
		return nil, fmt.Errorf("审批流程格式无效: %w", err)
	}
	if err := validateApprovalFlowShape(spec); err != nil {
		return nil, err
	}
	return spec, nil
}

func validateApprovalFlowShape(spec *ApprovalFlowSpec) error {
	if spec == nil || len(spec.Steps) == 0 {
		return errors.New("审批流程至少需要一个节点")
	}
	if len(spec.Steps) > ApprovalStepLimit {
		return fmt.Errorf("审批流程最多支持 %d 个节点", ApprovalStepLimit)
	}
	for i := range spec.Steps {
		step := &spec.Steps[i]
		step.Name = strings.TrimSpace(step.Name)
		if step.Name == "" {
			step.Name = fmt.Sprintf("第 %d 级审批", i+1)
		}
		approver := &step.Approver
		approver.RoleCode = strings.TrimSpace(approver.RoleCode)
		switch approver.Type {
		case ApprovalApproverTypeUser:
			if len(approver.UserIDs) == 0 {
				return fmt.Errorf("第 %d 级审批没有选择审批人", i+1)
			}
			approver.RoleCode = ""
		case ApprovalApproverTypeRole, ApprovalApproverTypeDepartmentRole:
			if approver.RoleCode == "" {
				return fmt.Errorf("第 %d 级审批没有选择角色", i+1)
			}
			approver.UserIDs = nil
		case ApprovalApproverTypeDepartmentHead, ApprovalApproverTypeSupervisor, ApprovalApproverTypeBusinessOwner:
			approver.UserIDs = nil
			approver.RoleCode = ""
		default:
			return fmt.Errorf("第 %d 级审批的审批人类型 %q 不受支持", i+1, approver.Type)
		}
	}
	return nil
}

// ApprovalDefinitionInput is the validated admin input of one flow version.
type ApprovalDefinitionInput struct {
	BusinessObjectCode string
	Name               string
	Description        string
	Spec               *ApprovalFlowSpec
}

// ApprovalDefinitionView decorates a definition row for the admin pages.
type ApprovalDefinitionView struct {
	Definition *odm_model.ApprovalDefinition
	ObjectName string
	StepCount  int
	Steps      []ApprovalStepSpec
}

// BuildApprovalDefinitionView decodes the stored document for rendering. A
// stored document that can not be decoded shows zero steps instead of failing
// the page, because it can only come from an older version.
func BuildApprovalDefinitionView(def *odm_model.ApprovalDefinition, objectName string) *ApprovalDefinitionView {
	view := &ApprovalDefinitionView{Definition: def, ObjectName: objectName}
	spec, err := ParseApprovalFlowSpec(def.DefinitionJSON)
	if err != nil {
		return view
	}
	view.Steps = spec.Steps
	view.StepCount = len(spec.Steps)
	return view
}

// SaveApprovalDefinition writes a new enabled version of one object's flow and
// disables the previous version. History instances keep pointing at the row they
// were submitted with.
func SaveApprovalDefinition(ctx context.Context, doer *user_model.User, input ApprovalDefinitionInput) (*odm_model.ApprovalDefinition, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, errors.New("需要登录后才能配置审批流程")
	}
	code := strings.TrimSpace(input.BusinessObjectCode)
	def, ok := BusinessObjectDefinitionByCode(code)
	if !ok {
		return nil, fmt.Errorf("业务对象 %s 未注册", code)
	}
	if !def.SupportsApproval {
		return nil, fmt.Errorf("%s不支持创建审批", def.Name)
	}
	spec := input.Spec
	if spec == nil {
		return nil, errors.New("审批流程不能为空")
	}
	if err := validateApprovalFlowShape(spec); err != nil {
		return nil, err
	}
	if err := validateApprovalFlowApprovers(ctx, spec); err != nil {
		return nil, err
	}

	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = def.Name + "创建审批"
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return nil, fmt.Errorf("序列化审批流程失败: %w", err)
	}

	flowCode := code + "_create"
	version, err := odm_model.MaxApprovalDefinitionVersion(ctx, flowCode)
	if err != nil {
		return nil, err
	}

	item := &odm_model.ApprovalDefinition{
		Code:               flowCode,
		BusinessObjectCode: code,
		Name:               name,
		Description:        strings.TrimSpace(input.Description),
		DefinitionJSON:     string(raw),
		Version:            version + 1,
		Enabled:            true,
		CreatedBy:          doer.ID,
		UpdatedBy:          doer.ID,
	}

	err = db.WithTx(ctx, func(ctx context.Context) error {
		if err := odm_model.DisableApprovalDefinitions(ctx, code, doer.ID); err != nil {
			return err
		}
		return odm_model.CreateApprovalDefinition(ctx, item)
	})
	if err != nil {
		return nil, err
	}
	return item, nil
}

// validateApprovalFlowApprovers checks the referenced users and roles at save
// time, so a flow never stores an approver that no longer exists.
func validateApprovalFlowApprovers(ctx context.Context, spec *ApprovalFlowSpec) error {
	for i, step := range spec.Steps {
		switch step.Approver.Type {
		case ApprovalApproverTypeUser:
			for _, id := range step.Approver.UserIDs {
				if err := requireApproverCandidate(ctx, id); err != nil {
					return fmt.Errorf("第 %d 级审批: %w", i+1, err)
				}
			}
		case ApprovalApproverTypeRole, ApprovalApproverTypeDepartmentRole:
			if _, err := enabledRoleByCode(ctx, step.Approver.RoleCode); err != nil {
				return fmt.Errorf("第 %d 级审批: %w", i+1, err)
			}
		}
	}
	return nil
}

// enabledRoleByCode returns the enabled role of one code and fails when it is
// missing or disabled.
func enabledRoleByCode(ctx context.Context, code string) (*odm_model.Role, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, errors.New("角色编码不能为空")
	}
	role := new(odm_model.Role)
	has, err := db.GetEngine(ctx).Where("code = ?", code).Get(role)
	if err != nil {
		return nil, fmt.Errorf("查询角色失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("角色 %s 不存在", code)
	}
	if !role.Enabled {
		return nil, fmt.Errorf("角色 %s 已停用，不能作为审批角色", role.Name)
	}
	return role, nil
}

// requireApproverCandidate rejects a missing, disabled or departed account. An
// approver that can not approve must fail the submit instead of being skipped.
func requireApproverCandidate(ctx context.Context, userID int64) error {
	if userID <= 0 {
		return errors.New("审批人不能为空")
	}
	user, err := user_model.GetUserByID(ctx, userID)
	if err != nil {
		return fmt.Errorf("审批人不存在: %w", err)
	}
	if !user.IsActive || user.ProhibitLogin {
		return fmt.Errorf("审批人 %s 的账号不可用", user.Name)
	}
	return nil
}

// SetApprovalDefinitionStatus switches one flow version on or off. Enabling a
// version disables the other enabled version of the same object, so an object
// never runs two flows at once.
func SetApprovalDefinitionStatus(ctx context.Context, doer *user_model.User, definitionID int64, enabled bool) error {
	if doer == nil || doer.ID <= 0 {
		return errors.New("需要登录后才能配置审批流程")
	}
	item, err := odm_model.GetApprovalDefinitionByID(ctx, definitionID)
	if err != nil {
		return err
	}
	if !enabled {
		return odm_model.SetApprovalDefinitionEnabled(ctx, item.ID, false, doer.ID)
	}
	if _, ok := BusinessObjectDefinitionByCode(item.BusinessObjectCode); !ok {
		return fmt.Errorf("业务对象 %s 已不再注册", item.BusinessObjectCode)
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		if err := odm_model.DisableApprovalDefinitions(ctx, item.BusinessObjectCode, doer.ID); err != nil {
			return err
		}
		return odm_model.SetApprovalDefinitionEnabled(ctx, item.ID, true, doer.ID)
	})
}

// ApprovalObjectNameMap returns business object code -> display name from the
// source registry, so a page never shows a bare code.
func ApprovalObjectNameMap() map[string]string {
	names := make(map[string]string, 16)
	for _, def := range ListBusinessObjectDefinitions() {
		names[def.Code] = def.Name
	}
	return names
}
