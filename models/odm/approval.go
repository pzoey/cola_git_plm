// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"gitea.dev/models/db"
)

// Approval status values. A business object carries only is_approved, so the
// approval state itself lives here and never on the business table.
const (
	ApprovalInstanceStatusPending   = "pending"
	ApprovalInstanceStatusApproved  = "approved"
	ApprovalInstanceStatusReturned  = "returned"
	ApprovalInstanceStatusCancelled = "cancelled"

	ApprovalTaskStatusPending   = "pending"
	ApprovalTaskStatusApproved  = "approved"
	ApprovalTaskStatusReturned  = "returned"
	ApprovalTaskStatusCancelled = "cancelled"
	// ApprovalTaskStatusWaitingAddSign pauses a normal task while the person it
	// asked for an add-sign opinion (加签) has not answered (APR-03).
	ApprovalTaskStatusWaitingAddSign = "waiting_add_sign"

	// Task kinds. A normal task is a flow node approver; an add-sign task only
	// gives an opinion back to its parent task and never decides the node.
	ApprovalTaskKindNormal  = "normal"
	ApprovalTaskKindAddSign = "add_sign"

	// Flow and step kinds of a code-generated instance (T34, v485). A
	// lead_review instance has a team acknowledge step and an owner approve
	// step; definition-based instances keep both empty.
	ApprovalFlowKindLeadReview  = "lead_review"
	ApprovalStepKindAcknowledge = "acknowledge"
	ApprovalStepKindApprove     = "approve"

	// Execution status tracks the post-approval business initialisation. It is
	// separate from the approval decision so a failed side effect can be retried
	// without re-opening the approval.
	ApprovalExecutionPending   = "pending"
	ApprovalExecutionRunning   = "running"
	ApprovalExecutionSucceeded = "succeeded"
	ApprovalExecutionFailed    = "failed"

	ApprovalActionSubmit       = "submit"
	ApprovalActionApprove      = "approve"
	ApprovalActionReturn       = "return"
	ApprovalActionAdminApprove = "admin_approve"
	ApprovalActionAdminReturn  = "admin_return"
	// ApprovalActionWithdraw is the initiator cancelling a running instance.
	ApprovalActionWithdraw = "withdraw"
	// ApprovalActionTransfer (转办) moves an open task to another approver in
	// the handover flow (T33 ORG-07). Comments and the flow status stay.
	ApprovalActionTransfer = "transfer"
	// ApprovalActionAddSign (加签) asks one more person for an opinion on an
	// open task; the person answers with agree or disagree and the task goes
	// back to its approver, who still decides (APR-03).
	ApprovalActionAddSign         = "add_sign"
	ApprovalActionAddSignAgree    = "add_sign_agree"
	ApprovalActionAddSignDisagree = "add_sign_disagree"
	// ApprovalActionAcknowledge is 「知悉并确认」 on an acknowledge step (T34).
	ApprovalActionAcknowledge = "acknowledge"
	// ApprovalActionNotifyFailed records a notification that could not be
	// delivered. It never rolls the business transaction back.
	ApprovalActionNotifyFailed = "notify_failed"

	ApprovalApproverTypeUser           = "user"
	ApprovalApproverTypeRole           = "role"
	ApprovalApproverTypeDepartmentHead = "department_manager"
	ApprovalApproverTypeSupervisor     = "initiator_manager"
	ApprovalApproverTypeDepartmentRole = "department_role"
	ApprovalApproverTypeBusinessOwner  = "business_owner"
)

// ApprovalDefinition is one version of the create-approval flow of one business
// object. Editing a flow writes a new row and disables the previous one, so a
// historical instance can always be read against the flow it was submitted with.
type ApprovalDefinition struct {
	ID int64 `xorm:"pk autoincr"`

	// Code is stable per flow and unique together with Version.
	Code string `xorm:"VARCHAR(100) NOT NULL UNIQUE(approval_definition_version)"`
	// BusinessObjectCode is the registered business object code. Only one
	// enabled definition may exist per business object; the service enforces it.
	BusinessObjectCode string `xorm:"VARCHAR(100) NOT NULL DEFAULT '' INDEX"`

	Name           string `xorm:"VARCHAR(255) NOT NULL"`
	Description    string `xorm:"VARCHAR(1000)"`
	DefinitionJSON string `xorm:"TEXT"`
	Version        int    `xorm:"NOT NULL DEFAULT 1 UNIQUE(approval_definition_version)"`
	Enabled        bool   `xorm:"NOT NULL DEFAULT true INDEX"`

	CreatedBy int64 `xorm:"NOT NULL DEFAULT 0"`
	UpdatedBy int64 `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (ApprovalDefinition) TableName() string { return "odm_approval_definition" }

// ApprovalInstance is one submission of one business object into the approval
// flow. The approver snapshot is frozen at submit time so later role or
// department changes never alter a running approval.
type ApprovalInstance struct {
	ID int64 `xorm:"pk autoincr"`

	BusinessType  string `xorm:"VARCHAR(100) NOT NULL INDEX"`
	BusinessID    int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	BusinessTitle string `xorm:"VARCHAR(255)"`

	DefinitionID      int64  `xorm:"NOT NULL DEFAULT 0"`
	DefinitionVersion int    `xorm:"NOT NULL DEFAULT 0"`
	ApproverSnapshot  string `xorm:"TEXT"`

	Status      string `xorm:"VARCHAR(20) NOT NULL INDEX"`
	CurrentStep int    `xorm:"NOT NULL DEFAULT 1"`

	// UniqueKey blocks a duplicated submit of the same business record from the
	// same parent instance, so pressing the form twice creates one instance.
	UniqueKey string `xorm:"VARCHAR(200) NOT NULL DEFAULT '' UNIQUE"`

	// ParentInstanceID links a resubmission to the returned instance it replaces.
	ParentInstanceID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`

	InitiatedBy   int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	TraceID       string `xorm:"VARCHAR(64)"`
	ExecutionNote string `xorm:"VARCHAR(1000)"`

	ExecutionStatus string     `xorm:"VARCHAR(20) NOT NULL DEFAULT 'pending'"`
	ExecutionError  string     `xorm:"TEXT"`
	DecidedAt       *time.Time `xorm:"index"`

	// BusinessSnapshotJSON freezes what the submitter sent for approval: the
	// business fields, extension fields, sub tables and attachment list at
	// submit time (APR-01). The detail page renders it instead of the live row.
	// Version 0 means the instance was submitted before snapshots existed.
	BusinessSnapshotJSON    string `xorm:"LONGTEXT"`
	BusinessSnapshotVersion int    `xorm:"NOT NULL DEFAULT 0"`

	// FlowKind marks an instance whose steps are generated by code instead of
	// a flow definition (v485); empty for definition-based instances.
	FlowKind string `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (ApprovalInstance) TableName() string { return "odm_approval_instance" }

// ApprovalTask is one assignee's decision inside one step. All tasks of a step
// must approve (全员会签); one return rejects the step.
type ApprovalTask struct {
	ID int64 `xorm:"pk autoincr"`

	InstanceID int64  `xorm:"NOT NULL DEFAULT 0 UNIQUE(approval_task_step) INDEX"`
	StepIndex  int    `xorm:"NOT NULL DEFAULT 1 UNIQUE(approval_task_step)"`
	StepName   string `xorm:"VARCHAR(255)"`

	AssigneeID   int64  `xorm:"NOT NULL DEFAULT 0 UNIQUE(approval_task_step) INDEX"`
	AssigneeName string `xorm:"VARCHAR(255)"`

	Status    string `xorm:"VARCHAR(20) NOT NULL INDEX"`
	Comment   string `xorm:"VARCHAR(2000)"`
	DecidedAt *time.Time

	// TaskKind is normal for a flow node approver and add_sign for an opinion
	// asked by ParentTaskID. AssignmentVersion grows on every transfer, add-sign
	// and resume, so a page rendered before the change cannot act on the task.
	TaskKind          string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'normal'"`
	ParentTaskID      int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	AssignmentVersion int    `xorm:"NOT NULL DEFAULT 0"`
	// StepKind is acknowledge or approve on a code-generated step (v485);
	// empty on definition-based steps, which are approve steps.
	StepKind string `xorm:"VARCHAR(20) NOT NULL DEFAULT ''"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (ApprovalTask) TableName() string { return "odm_approval_task" }

// ApprovalRecord is the append-only audit trail of an instance. Each row has
// its own request key; the old per-operator unique key is gone (v482).
type ApprovalRecord struct {
	ID int64 `xorm:"pk autoincr"`

	InstanceID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	TaskID     int64 `xorm:"NOT NULL DEFAULT 0"`
	StepIndex  int   `xorm:"NOT NULL DEFAULT 0"`

	Action       string `xorm:"VARCHAR(30) NOT NULL"`
	OperatorID   int64  `xorm:"NOT NULL DEFAULT 0"`
	OperatorName string `xorm:"VARCHAR(255)"`
	Comment      string `xorm:"VARCHAR(2000)"`
	Detail       string `xorm:"VARCHAR(2000)"`

	// ActionRequestKey makes one request or one system event a single record
	// (APR-02). A user action carries its request id ("req:..."), a system
	// event a key built from the instance, step and action ("inst:..."); rows
	// written before v482 carry "legacy:<id>".
	ActionRequestKey string `xorm:"VARCHAR(200) UNIQUE"`
	// FromUserID and ToUserID are the source and target of a transfer or an
	// add-sign, so loops and historical participants can be checked.
	FromUserID int64 `xorm:"NOT NULL DEFAULT 0"`
	ToUserID   int64 `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
}

func (ApprovalRecord) TableName() string { return "odm_approval_record" }

func init() {
	db.RegisterModel(new(ApprovalDefinition))
	db.RegisterModel(new(ApprovalInstance))
	db.RegisterModel(new(ApprovalTask))
	db.RegisterModel(new(ApprovalRecord))
}

// ApprovalDefinitionListOptions drives the admin definition page.
type ApprovalDefinitionListOptions struct {
	Keyword            string
	BusinessObjectCode string
	Enabled            string
	Page               int
	PageSize           int
}

func ListApprovalDefinitions(ctx context.Context, opts ApprovalDefinitionListOptions) ([]*ApprovalDefinition, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}

	countQuery := db.GetEngine(ctx).Table("odm_approval_definition")
	listQuery := db.GetEngine(ctx).Table("odm_approval_definition")

	if keyword := strings.TrimSpace(opts.Keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		condition := "(LOWER(code) LIKE ? OR LOWER(name) LIKE ? OR LOWER(business_object_code) LIKE ?)"
		countQuery = countQuery.Where(condition, like, like, like)
		listQuery = listQuery.Where(condition, like, like, like)
	}
	if code := strings.TrimSpace(opts.BusinessObjectCode); code != "" {
		countQuery = countQuery.And("business_object_code = ?", code)
		listQuery = listQuery.And("business_object_code = ?", code)
	}
	switch strings.TrimSpace(opts.Enabled) {
	case "enabled":
		countQuery = countQuery.And("enabled = ?", true)
		listQuery = listQuery.And("enabled = ?", true)
	case "disabled":
		countQuery = countQuery.And("enabled = ?", false)
		listQuery = listQuery.And("enabled = ?", false)
	}

	total, err := countQuery.Count(new(ApprovalDefinition))
	if err != nil {
		return nil, 0, fmt.Errorf("统计审批流程失败: %w", err)
	}

	items := make([]*ApprovalDefinition, 0, opts.PageSize)
	if err := listQuery.
		OrderBy("business_object_code ASC, version DESC, id DESC").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).
		Find(&items); err != nil {
		return nil, 0, fmt.Errorf("查询审批流程失败: %w", err)
	}
	return items, total, nil
}

func GetApprovalDefinitionByID(ctx context.Context, id int64) (*ApprovalDefinition, error) {
	if id <= 0 {
		return nil, fmt.Errorf("审批流程 ID 不正确")
	}
	item := new(ApprovalDefinition)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("GetApprovalDefinitionByID: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("审批流程不存在")
	}
	return item, nil
}

// GetEnabledApprovalDefinition returns the single enabled flow of one business
// object, or nil when the object is not under approval.
func GetEnabledApprovalDefinition(ctx context.Context, businessObjectCode string) (*ApprovalDefinition, error) {
	code := strings.TrimSpace(businessObjectCode)
	if code == "" {
		return nil, fmt.Errorf("业务对象编码不能为空")
	}
	item := new(ApprovalDefinition)
	has, err := db.GetEngine(ctx).Where("business_object_code = ? AND enabled = ?", code, true).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询启用中的审批流程失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// ListEnabledApprovalDefinitions returns every enabled flow keyed by business
// object code, so a list page can render the pending badge without a query per row.
func ListEnabledApprovalDefinitions(ctx context.Context) (map[string]*ApprovalDefinition, error) {
	items := make([]*ApprovalDefinition, 0, 16)
	if err := db.GetEngine(ctx).Where("enabled = ?", true).Find(&items); err != nil {
		return nil, fmt.Errorf("查询启用中的审批流程失败: %w", err)
	}
	result := make(map[string]*ApprovalDefinition, len(items))
	for _, item := range items {
		result[item.BusinessObjectCode] = item
	}
	return result, nil
}

// MaxApprovalDefinitionVersion returns the highest version of one flow code.
func MaxApprovalDefinitionVersion(ctx context.Context, code string) (int, error) {
	item := new(ApprovalDefinition)
	has, err := db.GetEngine(ctx).Where("code = ?", code).OrderBy("version DESC").Get(item)
	if err != nil {
		return 0, fmt.Errorf("查询审批流程版本失败: %w", err)
	}
	if !has {
		return 0, nil
	}
	return item.Version, nil
}

func CreateApprovalDefinition(ctx context.Context, item *ApprovalDefinition) error {
	if item == nil {
		return fmt.Errorf("审批流程不能为空")
	}
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("CreateApprovalDefinition: %w", err)
	}
	return nil
}

// DisableApprovalDefinitions turns off every enabled version of one flow code.
func DisableApprovalDefinitions(ctx context.Context, businessObjectCode string, updatedBy int64) error {
	_, err := db.GetEngine(ctx).
		Where("business_object_code = ? AND enabled = ?", businessObjectCode, true).
		Cols("enabled", "updated_by", "updated_at").
		Update(&ApprovalDefinition{Enabled: false, UpdatedBy: updatedBy, UpdatedAt: time.Now()})
	if err != nil {
		return fmt.Errorf("停用旧审批流程失败: %w", err)
	}
	return nil
}

// SetApprovalDefinitionEnabled switches one flow version on or off.
func SetApprovalDefinitionEnabled(ctx context.Context, id int64, enabled bool, updatedBy int64) error {
	affected, err := db.GetEngine(ctx).
		ID(id).
		Cols("enabled", "updated_by", "updated_at").
		Update(&ApprovalDefinition{Enabled: enabled, UpdatedBy: updatedBy, UpdatedAt: time.Now()})
	if err != nil {
		return fmt.Errorf("更新审批流程状态失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("审批流程不存在")
	}
	return nil
}

// ApprovalInstanceListOptions drives the admin instance page and the personal
// "my approvals" page with one shared set of filters.
type ApprovalInstanceListOptions struct {
	Keyword      string
	BusinessType string
	Status       string
	// InitiatedBy and AssigneeID are permission filters, not user input.
	InitiatedBy int64
	AssigneeID  int64
	Page        int
	PageSize    int
}

func ListApprovalInstances(ctx context.Context, opts ApprovalInstanceListOptions) ([]*ApprovalInstance, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}

	countQuery := db.GetEngine(ctx).Table("odm_approval_instance")
	listQuery := db.GetEngine(ctx).Table("odm_approval_instance")

	if keyword := strings.TrimSpace(opts.Keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		condition := "(LOWER(business_title) LIKE ? OR LOWER(business_type) LIKE ? OR LOWER(trace_id) LIKE ?)"
		countQuery = countQuery.Where(condition, like, like, like)
		listQuery = listQuery.Where(condition, like, like, like)
	}
	if type_ := strings.TrimSpace(opts.BusinessType); type_ != "" {
		countQuery = countQuery.And("business_type = ?", type_)
		listQuery = listQuery.And("business_type = ?", type_)
	}
	if status := strings.TrimSpace(opts.Status); status != "" {
		countQuery = countQuery.And("status = ?", status)
		listQuery = listQuery.And("status = ?", status)
	}
	if opts.InitiatedBy > 0 {
		countQuery = countQuery.And("initiated_by = ?", opts.InitiatedBy)
		listQuery = listQuery.And("initiated_by = ?", opts.InitiatedBy)
	}
	if opts.AssigneeID > 0 {
		sub := "id IN (SELECT instance_id FROM odm_approval_task WHERE assignee_id = ?)"
		countQuery = countQuery.And(sub, opts.AssigneeID)
		listQuery = listQuery.And(sub, opts.AssigneeID)
	}

	total, err := countQuery.Count(new(ApprovalInstance))
	if err != nil {
		return nil, 0, fmt.Errorf("统计审批实例失败: %w", err)
	}

	items := make([]*ApprovalInstance, 0, opts.PageSize)
	if err := listQuery.
		Omit("business_snapshot_json").
		OrderBy("id DESC").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).
		Find(&items); err != nil {
		return nil, 0, fmt.Errorf("查询审批实例失败: %w", err)
	}
	return items, total, nil
}

// ListFailedApprovalExecutions returns approved instances whose post-approval
// initialisation failed, so the maintenance job can retry them.
func ListFailedApprovalExecutions(ctx context.Context, limit int) ([]*ApprovalInstance, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	items := make([]*ApprovalInstance, 0, limit)
	err := db.GetEngine(ctx).
		Where("status = ?", ApprovalInstanceStatusApproved).
		And("execution_status = ?", ApprovalExecutionFailed).
		OrderBy("id ASC").
		Limit(limit).
		Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询待重试审批失败: %w", err)
	}
	return items, nil
}

func GetApprovalInstanceByID(ctx context.Context, id int64) (*ApprovalInstance, error) {
	if id <= 0 {
		return nil, fmt.Errorf("审批实例 ID 不正确")
	}
	item := new(ApprovalInstance)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("GetApprovalInstanceByID: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("审批实例不存在")
	}
	return item, nil
}

// GetApprovalInstanceByUniqueKey returns the instance created by an earlier
// submit with the same key, so a repeated submit is answered with the first one.
func GetApprovalInstanceByUniqueKey(ctx context.Context, key string) (*ApprovalInstance, error) {
	if strings.TrimSpace(key) == "" {
		return nil, nil
	}
	item := new(ApprovalInstance)
	has, err := db.GetEngine(ctx).Where("unique_key = ?", key).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询审批实例失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// GetPendingApprovalInstanceByBusiness returns the running instance of one
// business record. A record may have at most one running instance.
func GetPendingApprovalInstanceByBusiness(ctx context.Context, businessType string, businessID int64) (*ApprovalInstance, error) {
	if businessID <= 0 {
		return nil, nil
	}
	item := new(ApprovalInstance)
	has, err := db.GetEngine(ctx).
		Where("business_type = ? AND business_id = ? AND status = ?", businessType, businessID, ApprovalInstanceStatusPending).
		Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询进行中的审批失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// ListPendingApprovalBusinessIDs returns the business IDs of every running
// instance of one object, so a list page can show the pending badge in one query.
func ListPendingApprovalBusinessIDs(ctx context.Context, businessType string) (map[int64]int64, error) {
	items := make([]*ApprovalInstance, 0, 64)
	if err := db.GetEngine(ctx).
		Where("business_type = ? AND status = ?", businessType, ApprovalInstanceStatusPending).
		Cols("business_id", "id").
		Find(&items); err != nil {
		return nil, fmt.Errorf("查询待审批业务对象失败: %w", err)
	}
	result := make(map[int64]int64, len(items))
	for _, item := range items {
		result[item.BusinessID] = item.ID
	}
	return result, nil
}

func CreateApprovalInstance(ctx context.Context, item *ApprovalInstance) error {
	if item == nil {
		return fmt.Errorf("审批实例不能为空")
	}
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("CreateApprovalInstance: %w", err)
	}
	return nil
}

// LockApprovalInstance reloads the instance inside a transaction and takes a
// row lock on MySQL/PostgreSQL by writing a no-op update.
func LockApprovalInstance(ctx context.Context, id int64) (*ApprovalInstance, error) {
	if !db.InTransaction(ctx) {
		return nil, fmt.Errorf("审批操作必须在事务内执行")
	}
	if _, err := db.GetEngine(ctx).ID(id).SetExpr("id", "id").NoAutoTime().Update(new(ApprovalInstance)); err != nil {
		return nil, fmt.Errorf("锁定审批实例失败: %w", err)
	}
	return GetApprovalInstanceByID(ctx, id)
}

// UpdateApprovalInstanceProgress saves the decision columns of one instance.
func UpdateApprovalInstanceProgress(ctx context.Context, item *ApprovalInstance) error {
	if item == nil || item.ID <= 0 {
		return fmt.Errorf("审批实例不正确")
	}
	affected, err := db.GetEngine(ctx).ID(item.ID).
		Cols("status", "current_step", "decided_at", "updated_at").
		Update(item)
	if err != nil {
		return fmt.Errorf("更新审批实例失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("审批实例不存在")
	}
	return nil
}

// UpdateApprovalInstanceSnapshot stores the frozen submission snapshot of one
// instance. It runs in the submit transaction after the business row and its
// sub records are written, so the snapshot is what the submitter sent.
func UpdateApprovalInstanceSnapshot(ctx context.Context, id int64, raw string, version int) error {
	if id <= 0 {
		return fmt.Errorf("审批实例 ID 不正确")
	}
	affected, err := db.GetEngine(ctx).ID(id).
		Cols("business_snapshot_json", "business_snapshot_version").
		NoAutoTime().
		Update(&ApprovalInstance{BusinessSnapshotJSON: raw, BusinessSnapshotVersion: version})
	if err != nil {
		return fmt.Errorf("保存送审快照失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("审批实例不存在")
	}
	return nil
}

// UpdateApprovalInstanceExecution saves the post-approval initialisation state.
func UpdateApprovalInstanceExecution(ctx context.Context, id int64, status, message string) error {
	affected, err := db.GetEngine(ctx).ID(id).
		Cols("execution_status", "execution_error", "execution_note", "updated_at").
		Update(&ApprovalInstance{
			ExecutionStatus: status,
			ExecutionError:  message,
			ExecutionNote:   message,
			UpdatedAt:       time.Now(),
		})
	if err != nil {
		return fmt.Errorf("更新审批执行状态失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("审批实例不存在")
	}
	return nil
}

func CreateApprovalTask(ctx context.Context, item *ApprovalTask) error {
	if item == nil {
		return fmt.Errorf("审批任务不能为空")
	}
	if item.TaskKind == "" {
		item.TaskKind = ApprovalTaskKindNormal
	}
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("CreateApprovalTask: %w", err)
	}
	return nil
}

// CreateApprovalTasks inserts every assignee of one step.
func CreateApprovalTasks(ctx context.Context, items []*ApprovalTask) error {
	if len(items) == 0 {
		return nil
	}
	for _, item := range items {
		if item != nil && item.TaskKind == "" {
			item.TaskKind = ApprovalTaskKindNormal
		}
	}
	if _, err := db.GetEngine(ctx).Insert(items); err != nil {
		return fmt.Errorf("创建审批任务失败: %w", err)
	}
	return nil
}

// approvalOpenTaskStatuses are the statuses that keep a step from advancing:
// a pending task and a normal task waiting for its add-sign opinion.
var approvalOpenTaskStatuses = []string{ApprovalTaskStatusPending, ApprovalTaskStatusWaitingAddSign}

// CountPendingApprovalTasks counts the open tasks of one step: pending tasks
// and tasks waiting for an add-sign opinion. The step only advances when this
// reaches zero (全员会签).
func CountPendingApprovalTasks(ctx context.Context, instanceID int64, stepIndex int) (int64, error) {
	if instanceID <= 0 {
		return 0, fmt.Errorf("审批实例 ID 不正确")
	}
	return db.GetEngine(ctx).
		Where("instance_id = ? AND step_index = ?", instanceID, stepIndex).
		In("status", approvalOpenTaskStatuses).
		Count(new(ApprovalTask))
}

// ListApprovalTasksByInstance returns every task of one instance.
func ListApprovalTasksByInstance(ctx context.Context, instanceID int64) ([]*ApprovalTask, error) {
	items := make([]*ApprovalTask, 0, 8)
	if err := db.GetEngine(ctx).
		Where("instance_id = ?", instanceID).
		OrderBy("step_index ASC, id ASC").
		Find(&items); err != nil {
		return nil, fmt.Errorf("查询审批任务失败: %w", err)
	}
	return items, nil
}

func GetApprovalTaskByID(ctx context.Context, id int64) (*ApprovalTask, error) {
	if id <= 0 {
		return nil, fmt.Errorf("审批任务 ID 不正确")
	}
	item := new(ApprovalTask)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("GetApprovalTaskByID: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("审批任务不存在")
	}
	return item, nil
}

// DecideApprovalTask records one decision. The WHERE clause carries the pending
// status, so a repeated submit changes nothing and the caller can tell whether
// this call made the decision.
func DecideApprovalTask(ctx context.Context, taskID int64, status, comment string) (bool, error) {
	now := time.Now()
	affected, err := db.GetEngine(ctx).
		Where("id = ? AND status = ?", taskID, ApprovalTaskStatusPending).
		Cols("status", "comment", "decided_at", "updated_at").
		Update(&ApprovalTask{Status: status, Comment: comment, DecidedAt: &now, UpdatedAt: now})
	if err != nil {
		return false, fmt.Errorf("更新审批任务失败: %w", err)
	}
	return affected > 0, nil
}

// ApprovalTaskExpect is the state a caller read before changing a task. The
// update only applies when the row still has it, so a concurrent transfer,
// add-sign or decision makes the second writer fail instead of overwriting.
type ApprovalTaskExpect struct {
	TaskID     int64
	AssigneeID int64
	Status     string
	Version    int
}

// UpdateApprovalTaskIfCurrent applies changes to one task when it still has
// the expected assignee, status and assignment version (compare and set).
func UpdateApprovalTaskIfCurrent(ctx context.Context, expect ApprovalTaskExpect, changes map[string]any) (bool, error) {
	if expect.TaskID <= 0 || len(changes) == 0 {
		return false, fmt.Errorf("审批任务更新参数不正确")
	}
	changes["updated_at"] = time.Now()
	affected, err := db.GetEngine(ctx).Table(new(ApprovalTask)).
		Where("id = ? AND assignee_id = ? AND status = ? AND assignment_version = ?",
			expect.TaskID, expect.AssigneeID, expect.Status, expect.Version).
		Update(changes)
	if err != nil {
		return false, fmt.Errorf("更新审批任务失败: %w", err)
	}
	return affected == 1, nil
}

// CloseOpenApprovalTasks closes the open tasks of one instance (pending and
// waiting for an add-sign opinion) with one status. kind limits the close to
// normal or add-sign tasks; an empty kind closes both. exceptTaskID keeps the
// task the caller already decided.
func CloseOpenApprovalTasks(ctx context.Context, instanceID int64, kind, status, comment string, exceptTaskID int64) error {
	if instanceID <= 0 {
		return fmt.Errorf("审批实例 ID 不正确")
	}
	now := time.Now()
	sess := db.GetEngine(ctx).Table(new(ApprovalTask)).
		Where("instance_id = ? AND id <> ?", instanceID, exceptTaskID).
		In("status", approvalOpenTaskStatuses)
	if kind != "" {
		sess = sess.And("task_kind = ?", kind)
	}
	changes := map[string]any{"status": status, "decided_at": now, "updated_at": now}
	if comment != "" {
		changes["comment"] = comment
	}
	if _, err := sess.Update(changes); err != nil {
		return fmt.Errorf("关闭审批任务失败: %w", err)
	}
	return nil
}

// approvalTaskActionableCond keeps only the tasks a user can act on now: the
// instance is still running and the task belongs to its current step. Older
// rows left pending by a return before APR-02 never reach an inbox again.
const approvalTaskActionableCond = "EXISTS (SELECT 1 FROM odm_approval_instance WHERE odm_approval_instance.id = odm_approval_task.instance_id AND odm_approval_instance.status = ? AND odm_approval_instance.current_step = odm_approval_task.step_index)"

// ListApprovalTasksForUser returns the running tasks assigned to one account.
func ListApprovalTasksForUser(ctx context.Context, userID int64, limit int) ([]*ApprovalTask, error) {
	if userID <= 0 {
		return nil, fmt.Errorf("用户 ID 不正确")
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	items := make([]*ApprovalTask, 0, limit)
	if err := db.GetEngine(ctx).
		Where("assignee_id = ? AND status = ?", userID, ApprovalTaskStatusPending).
		And(approvalTaskActionableCond, ApprovalInstanceStatusPending).
		OrderBy("id DESC").
		Limit(limit).
		Find(&items); err != nil {
		return nil, fmt.Errorf("查询我的审批任务失败: %w", err)
	}
	return items, nil
}

// ListApprovalTasksForUserPage returns one page of the running tasks of one
// account, newest first, with the total number of running tasks.
func ListApprovalTasksForUserPage(ctx context.Context, userID int64, page, pageSize int) ([]*ApprovalTask, int64, error) {
	if userID <= 0 {
		return nil, 0, fmt.Errorf("用户 ID 不正确")
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	total, err := CountApprovalTasksForUser(ctx, userID)
	if err != nil {
		return nil, 0, fmt.Errorf("统计我的审批任务失败: %w", err)
	}
	items := make([]*ApprovalTask, 0, pageSize)
	if err := db.GetEngine(ctx).
		Where("assignee_id = ? AND status = ?", userID, ApprovalTaskStatusPending).
		And(approvalTaskActionableCond, ApprovalInstanceStatusPending).
		OrderBy("id DESC").
		Limit(pageSize, (page-1)*pageSize).
		Find(&items); err != nil {
		return nil, 0, fmt.Errorf("查询我的审批任务失败: %w", err)
	}
	return items, total, nil
}

// CountApprovalTasksForUser counts the running tasks of one account for the
// badge. A task waiting for an add-sign opinion is not counted: its holder
// cannot act until the opinion is back.
func CountApprovalTasksForUser(ctx context.Context, userID int64) (int64, error) {
	if userID <= 0 {
		return 0, nil
	}
	return db.GetEngine(ctx).
		Where("assignee_id = ? AND status = ?", userID, ApprovalTaskStatusPending).
		And(approvalTaskActionableCond, ApprovalInstanceStatusPending).
		Count(new(ApprovalTask))
}

// ListOpenApprovalTasksOfUser returns every task one account still holds on a
// running instance: pending ones and ones waiting for an add-sign opinion.
// The resignation handover moves exactly these.
func ListOpenApprovalTasksOfUser(ctx context.Context, userID int64) ([]*ApprovalTask, error) {
	items := make([]*ApprovalTask, 0, 8)
	if userID <= 0 {
		return items, nil
	}
	if err := db.GetEngine(ctx).
		Where("assignee_id = ?", userID).
		In("status", approvalOpenTaskStatuses).
		And(approvalTaskActionableCond, ApprovalInstanceStatusPending).
		Asc("id").
		Find(&items); err != nil {
		return nil, fmt.Errorf("查询待办审批任务失败: %w", err)
	}
	return items, nil
}

// ListApprovalInstancesHandledBy returns the instances one account took part
// in as an approver or add-sign person, or transferred away, newest first.
// It backs the 「已办理」 list and the read-only access of former handlers.
func ListApprovalInstancesHandledBy(ctx context.Context, userID int64, page, pageSize int) ([]*ApprovalInstance, int64, error) {
	if userID <= 0 {
		return nil, 0, fmt.Errorf("用户 ID 不正确")
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	cond := "(id IN (SELECT instance_id FROM odm_approval_task WHERE assignee_id = ? AND status IN (?, ?)) OR " +
		"id IN (SELECT instance_id FROM odm_approval_record WHERE (operator_id = ? OR from_user_id = ?) AND action NOT IN (?, ?, ?)))"
	args := []any{
		userID, ApprovalTaskStatusApproved, ApprovalTaskStatusReturned,
		userID, userID, ApprovalActionSubmit, ApprovalActionWithdraw, ApprovalActionNotifyFailed,
	}
	total, err := db.GetEngine(ctx).Table("odm_approval_instance").Where(cond, args...).Count(new(ApprovalInstance))
	if err != nil {
		return nil, 0, fmt.Errorf("统计已办理审批失败: %w", err)
	}
	items := make([]*ApprovalInstance, 0, pageSize)
	if err := db.GetEngine(ctx).Table("odm_approval_instance").Where(cond, args...).
		Omit("business_snapshot_json").
		OrderBy("updated_at DESC, id DESC").
		Limit(pageSize, (page-1)*pageSize).
		Find(&items); err != nil {
		return nil, 0, fmt.Errorf("查询已办理审批失败: %w", err)
	}
	return items, total, nil
}

// IsApprovalParticipant reports whether one account ever held a task of the
// instance or appears in its records as operator or transfer source.
func IsApprovalParticipant(ctx context.Context, instanceID, userID int64) (bool, error) {
	if instanceID <= 0 || userID <= 0 {
		return false, nil
	}
	has, err := db.GetEngine(ctx).Where("instance_id = ? AND assignee_id = ?", instanceID, userID).Exist(new(ApprovalTask))
	if err != nil || has {
		return has, err
	}
	return db.GetEngine(ctx).
		Where("instance_id = ? AND (operator_id = ? OR from_user_id = ?)", instanceID, userID, userID).
		Exist(new(ApprovalRecord))
}

// HasApprovalTransferFrom reports whether a task was ever transferred away
// from one account, so a transfer back to it can be refused as a loop.
func HasApprovalTransferFrom(ctx context.Context, taskID, userID int64) (bool, error) {
	return db.GetEngine(ctx).
		Where("task_id = ? AND action = ? AND from_user_id = ?", taskID, ApprovalActionTransfer, userID).
		Exist(new(ApprovalRecord))
}

// approvalRecordAutoSeq keeps fallback request keys distinct inside one process.
var approvalRecordAutoSeq atomic.Int64

// CreateApprovalRecord appends one record. A caller should pass an explicit
// ActionRequestKey; a record without one gets a unique fallback key, so it is
// always stored but never deduplicated.
func CreateApprovalRecord(ctx context.Context, item *ApprovalRecord) error {
	if item == nil {
		return fmt.Errorf("审批记录不能为空")
	}
	item.ActionRequestKey = strings.TrimSpace(item.ActionRequestKey)
	if item.ActionRequestKey == "" {
		item.ActionRequestKey = fmt.Sprintf("auto:%d:%s:%d:%d", item.InstanceID, item.Action, time.Now().UnixNano(), approvalRecordAutoSeq.Add(1))
	}
	if len(item.ActionRequestKey) > 200 {
		return fmt.Errorf("审批记录请求键过长")
	}
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("CreateApprovalRecord: %w", err)
	}
	return nil
}

// GetApprovalRecordByRequestKey returns the record written for one request
// key, or nil. A repeated request is answered from it instead of acting twice.
func GetApprovalRecordByRequestKey(ctx context.Context, key string) (*ApprovalRecord, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil, nil
	}
	item := new(ApprovalRecord)
	has, err := db.GetEngine(ctx).Where("action_request_key = ?", key).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询审批记录失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

func ListApprovalRecordsByInstance(ctx context.Context, instanceID int64) ([]*ApprovalRecord, error) {
	items := make([]*ApprovalRecord, 0, 16)
	if err := db.GetEngine(ctx).
		Where("instance_id = ?", instanceID).
		OrderBy("id ASC").
		Find(&items); err != nil {
		return nil, fmt.Errorf("查询审批记录失败: %w", err)
	}
	return items, nil
}

// GetLatestApprovalInstanceByBusiness returns the newest approval instance of
// one business record, or nil when the record never entered an approval flow.
func GetLatestApprovalInstanceByBusiness(ctx context.Context, businessType string, businessID int64) (*ApprovalInstance, error) {
	if businessID <= 0 {
		return nil, nil
	}
	item := new(ApprovalInstance)
	has, err := db.GetEngine(ctx).
		Where("business_type = ? AND business_id = ?", businessType, businessID).
		OrderBy("id DESC").
		Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询审批实例失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}
