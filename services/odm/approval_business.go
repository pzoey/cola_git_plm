// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

// ApprovalBusinessAdapter connects one registered business object to the
// approval service. The registry is the single place that knows which table and
// which owner column belongs to an object; the approval code stays generic.
type ApprovalBusinessAdapter struct {
	Code string
	// OwnerColumn is the column that holds the responsible user. An empty value
	// means the object has no owner, so a business_owner step fails explicitly.
	OwnerColumn string
	// Finalize runs the post-approval business initialisation. It must be
	// idempotent because a failed execution can be retried.
	Finalize func(ctx context.Context, instance *odm_model.ApprovalInstance) error
	// BuildSnapshot freezes the submitted document of one record (APR-01). It
	// runs in the submit transaction after the row and its sub records exist.
	BuildSnapshot approvalSnapshotBuilder
	// ValidateSubmission refuses a submit whose record is not ready for approval.
	// It runs in the submit transaction before the snapshot is taken.
	ValidateSubmission func(ctx context.Context, businessID int64) error
	// ApplyApproved makes the record effective in the decision transaction,
	// after is_approved is set: the project review event, the requirement
	// effective event. It must not call outside services.
	ApplyApproved func(ctx context.Context, businessID, operatorID int64, traceID string) error
	// ReleaseSubmission undoes what a running submission reserved when the
	// instance is returned or withdrawn. The record itself stays unapproved.
	ReleaseSubmission func(ctx context.Context, instance *odm_model.ApprovalInstance) error
}

var approvalBusinessAdapters = map[string]*ApprovalBusinessAdapter{}

// RegisterApprovalAdapter declares the approval behaviour of one object.
func RegisterApprovalAdapter(adapter *ApprovalBusinessAdapter) {
	if adapter == nil || strings.TrimSpace(adapter.Code) == "" {
		return
	}
	approvalBusinessAdapters[adapter.Code] = adapter
}

// ApprovalBusinessAdapterOf returns the adapter of one object, or nil when the
// object has no adapter (no owner resolution, no finalisation).
func ApprovalBusinessAdapterOf(code string) *ApprovalBusinessAdapter {
	return approvalBusinessAdapters[strings.TrimSpace(code)]
}

// ResolveApprovalBusinessOwner returns the responsible user of one record.
func ResolveApprovalBusinessOwner(ctx context.Context, businessType string, businessID int64) (int64, error) {
	adapter := ApprovalBusinessAdapterOf(businessType)
	if adapter == nil || adapter.OwnerColumn == "" {
		return 0, nil
	}
	def, ok := BusinessObjectDefinitionByCode(businessType)
	if !ok {
		return 0, fmt.Errorf("业务对象 %s 未注册", businessType)
	}
	// Table and column come from source constants only, never from user input.
	var row struct {
		OwnerID int64 `xorm:"owner_id"`
	}
	found, err := db.GetEngine(ctx).
		SQL("SELECT "+adapter.OwnerColumn+" AS owner_id FROM "+def.TableName+" WHERE id = ?", businessID).
		Get(&row)
	if err != nil {
		return 0, fmt.Errorf("查询业务对象负责人失败: %w", err)
	}
	if !found {
		return 0, fmt.Errorf("业务记录不存在")
	}
	return row.OwnerID, nil
}

// approvalTableName returns the table of one registered object.
func approvalTableName(code string) (string, error) {
	def, ok := BusinessObjectDefinitionByCode(code)
	if !ok {
		return "", fmt.Errorf("业务对象 %s 未注册", code)
	}
	return def.TableName, nil
}

// markBusinessRecordApproved flips is_approved for one record. It is the only
// writer of that column, so no request payload can approve a record. It runs
// in the approval decision transaction; a requirement taking effect records
// its T05 event in the same transaction through the adapter ApplyApproved hook.
func markBusinessRecordApproved(ctx context.Context, businessType string, businessID, operatorID int64, traceID string) error {
	table, err := approvalTableName(businessType)
	if err != nil {
		return err
	}
	if businessID <= 0 {
		return errors.New("业务记录 ID 不正确")
	}
	if _, err := db.GetEngine(ctx).Exec("UPDATE "+table+" SET is_approved = ? WHERE id = ?", true, businessID); err != nil {
		return fmt.Errorf("更新业务对象审批状态失败: %w", err)
	}
	if adapter := ApprovalBusinessAdapterOf(businessType); adapter != nil && adapter.ApplyApproved != nil {
		return adapter.ApplyApproved(ctx, businessID, operatorID, traceID)
	}
	return nil
}

// releaseApprovalSubmission runs the release hook of a returned or withdrawn
// instance inside its decision transaction.
func releaseApprovalSubmission(ctx context.Context, instance *odm_model.ApprovalInstance) error {
	if instance == nil {
		return nil
	}
	if adapter := ApprovalBusinessAdapterOf(instance.BusinessType); adapter != nil && adapter.ReleaseSubmission != nil {
		if err := adapter.ReleaseSubmission(ctx, instance); err != nil {
			return err
		}
	}
	return releaseCodeFlow(ctx, instance)
}

// approvalSystemEventKey is the request key of a record the flow writes by
// itself (submit, entering a step, withdraw, an administrator step decision).
// The instance lock plus the step make it unique.
func approvalSystemEventKey(instanceID int64, stepIndex int, action string) string {
	return fmt.Sprintf("inst:%d:step:%d:%s", instanceID, stepIndex, action)
}

// RunApprovalFinalizer executes the post-approval initialisation of one
// instance. It only runs when the decision is approved and the execution has not
// succeeded yet, so a retry can never repeat a completed step.
func RunApprovalFinalizer(ctx context.Context, instance *odm_model.ApprovalInstance) error {
	if instance == nil {
		return errors.New("审批实例不能为空")
	}
	if instance.Status != odm_model.ApprovalInstanceStatusApproved {
		return nil
	}
	if instance.ExecutionStatus == odm_model.ApprovalExecutionSucceeded {
		return nil
	}

	adapter := ApprovalBusinessAdapterOf(instance.BusinessType)
	if adapter == nil || adapter.Finalize == nil {
		return odm_model.UpdateApprovalInstanceExecution(ctx, instance.ID, odm_model.ApprovalExecutionSucceeded, "")
	}

	if err := odm_model.UpdateApprovalInstanceExecution(ctx, instance.ID, odm_model.ApprovalExecutionRunning, ""); err != nil {
		return err
	}
	if err := adapter.Finalize(ctx, instance); err != nil {
		// The approval decision stands; only the initialisation failed and can be
		// retried from the admin page.
		_ = odm_model.UpdateApprovalInstanceExecution(ctx, instance.ID, odm_model.ApprovalExecutionFailed, err.Error())
		return err
	}
	return odm_model.UpdateApprovalInstanceExecution(ctx, instance.ID, odm_model.ApprovalExecutionSucceeded, "")
}

// NewApprovalTraceID builds the correlation id that ties a submit, its approval
// rows and the resulting change records together.
func NewApprovalTraceID() string {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("t%d", nowUnixNano())
	}
	return hex.EncodeToString(buf)
}

// BuildApprovalSubmitKey ties one rendered form to one approval instance. The key
// is stored as a unique column, so a double submit hits the constraint and the
// whole transaction rolls back instead of creating a second record.
func BuildApprovalSubmitKey(businessType, token string) string {
	token = strings.TrimSpace(token)
	if token == "" {
		return ""
	}
	return businessType + ":" + token
}

func init() {
	RegisterApprovalAdapter(&ApprovalBusinessAdapter{Code: "customer", OwnerColumn: "owner_id", BuildSnapshot: buildCustomerApprovalSnapshot})
	RegisterApprovalAdapter(&ApprovalBusinessAdapter{Code: "lead", OwnerColumn: "owner_id", BuildSnapshot: buildLeadApprovalSnapshot})
	RegisterApprovalAdapter(&ApprovalBusinessAdapter{
		Code: "project", OwnerColumn: "owner_id", BuildSnapshot: buildProjectApprovalSnapshot,
		ApplyApproved: func(ctx context.Context, businessID, _ int64, traceID string) error {
			return enqueueProjectReview(ctx, businessID, traceID)
		},
	})
	RegisterApprovalAdapter(&ApprovalBusinessAdapter{
		Code: "requirement", OwnerColumn: "owner_id", BuildSnapshot: buildRequirementApprovalSnapshot,
		ApplyApproved: emitRequirementEffective,
	})
	RegisterApprovalAdapter(&ApprovalBusinessAdapter{Code: "project_task", OwnerColumn: "assignee_id", BuildSnapshot: buildProjectTaskApprovalSnapshot})
	RegisterApprovalAdapter(&ApprovalBusinessAdapter{Code: "brand", BuildSnapshot: buildBrandApprovalSnapshot})
	RegisterApprovalAdapter(&ApprovalBusinessAdapter{Code: "supplier", BuildSnapshot: buildSupplierApprovalSnapshot})
	RegisterApprovalAdapter(&ApprovalBusinessAdapter{Code: "material", BuildSnapshot: buildMaterialApprovalSnapshot})
	RegisterApprovalAdapter(&ApprovalBusinessAdapter{Code: "material_inquiry"})
	RegisterApprovalAdapter(&ApprovalBusinessAdapter{Code: "product_release"})
}
