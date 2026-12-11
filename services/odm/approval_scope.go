// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"

	"xorm.io/builder"
)

// ErrBusinessNotApproved is returned when a caller reaches a record that exists
// but is still waiting for its create approval.
var ErrBusinessNotApproved = errors.New("该记录尚未通过审批")

// approvalVisibilityCond is the SQL condition that hides unapproved records. The
// initiator keeps seeing their own running or returned submission so they can
// follow or resubmit it; everyone else only sees approved rows.
func approvalVisibilityCond(objectCode string, userID int64) builder.Cond {
	def, ok := BusinessObjectDefinitionByCode(objectCode)
	if !ok || !def.SupportsApproval {
		return nil
	}
	approved := builder.Eq{"is_approved": true}
	if userID <= 0 {
		return approved
	}
	return builder.Or(approved, builder.In("id", builder.Select("business_id").
		From("odm_approval_instance").
		Where(builder.And(
			builder.Expr("business_type = ? AND initiated_by = ?", objectCode, userID),
			builder.In("status", odm_model.ApprovalInstanceStatusPending, odm_model.ApprovalInstanceStatusReturned, odm_model.ApprovalInstanceStatusCancelled),
		))))
}

// CombineApprovalVisibility ANDs the approval condition into an existing list
// condition, so the database filters both in one statement.
func CombineApprovalVisibility(objectCode string, userID int64, cond builder.Cond) builder.Cond {
	approval := approvalVisibilityCond(objectCode, userID)
	switch {
	case approval == nil:
		return cond
	case cond == nil:
		return approval
	default:
		return builder.And(cond, approval)
	}
}

// scopeWithApproval combines a data scope condition with the approval
// visibility of one object, so both filters run in the same SQL statement.
func scopeWithApproval(objectCode string, doer *user_model.User, cond builder.Cond) builder.Cond {
	userID := int64(0)
	if doer != nil {
		userID = doer.ID
	}
	return CombineApprovalVisibility(objectCode, userID, cond)
}

// BusinessListCond returns the full list condition of one object: the data
// permission scope combined with the approval visibility.
func BusinessListCond(ctx context.Context, doer *user_model.User, objectCode string) (builder.Cond, error) {
	scope, err := DataScopeCond(ctx, doer, objectCode)
	if err != nil {
		return nil, err
	}
	userID := int64(0)
	if doer != nil {
		userID = doer.ID
	}
	return CombineApprovalVisibility(objectCode, userID, scope), nil
}

// EnsureBusinessReadable checks both the data permission and the approval state
// of one record and returns a specific error so the page can explain it.
func EnsureBusinessReadable(ctx context.Context, doer *user_model.User, objectCode string, objectID int64) error {
	if err := EnsureCanReadData(ctx, doer, objectCode, objectID); err != nil {
		return err
	}
	def, ok := BusinessObjectDefinitionByCode(objectCode)
	if !ok || !def.SupportsApproval {
		return nil
	}
	approved, err := IsBusinessRecordApproved(ctx, objectCode, objectID)
	if err != nil {
		return err
	}
	if approved {
		return nil
	}
	// The initiator may still open their own pending record; the read scope check
	// above already proved that.
	if doer != nil && doer.ID > 0 {
		mine, err := isApprovalInitiator(ctx, objectCode, objectID, doer.ID)
		if err != nil {
			return err
		}
		if mine {
			return nil
		}
	}
	return ErrBusinessNotApproved
}

// ErrBusinessPendingApproval is returned for a write on a record that is still
// running through its create approval. A returned record is not pending, so it
// can be corrected and resubmitted.
var ErrBusinessPendingApproval = errors.New("该记录正在审批中，暂不能修改或删除")

// EnsureBusinessWritable blocks every write on a record that waits for its
// create approval. It is called by the update, status and delete entry points of
// every object that supports approval, so the rule lives in one place.
func EnsureBusinessWritable(ctx context.Context, objectCode string, objectID int64) error {
	def, ok := BusinessObjectDefinitionByCode(objectCode)
	if !ok || !def.SupportsApproval {
		return nil
	}
	if objectID <= 0 {
		return nil
	}
	approved, err := IsBusinessRecordApproved(ctx, objectCode, objectID)
	if err != nil {
		return err
	}
	if approved {
		return nil
	}
	pending, err := odm_model.GetPendingApprovalInstanceByBusiness(ctx, objectCode, objectID)
	if err != nil {
		return err
	}
	if pending != nil {
		return ErrBusinessPendingApproval
	}
	// T34: an initial work item is locked while its lead review round runs.
	if objectCode == "requirement" {
		locked, err := requirementLockedByLeadReview(ctx, objectID)
		if err != nil {
			return err
		}
		if locked {
			return ErrBusinessPendingApproval
		}
	}
	return nil
}

// IsBusinessRecordApproved reads the approval flag of one record.
func IsBusinessRecordApproved(ctx context.Context, objectCode string, objectID int64) (bool, error) {
	table, err := approvalTableName(objectCode)
	if err != nil {
		return false, err
	}
	if objectID <= 0 {
		return false, nil
	}
	var row struct {
		IsApproved bool `xorm:"is_approved"`
	}
	found, err := db.GetEngine(ctx).SQL("SELECT is_approved FROM "+table+" WHERE id = ?", objectID).Get(&row)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	return row.IsApproved, nil
}

// isApprovalInitiator reports whether the user submitted the record and it is not
// approved yet.
func isApprovalInitiator(ctx context.Context, objectCode string, objectID, userID int64) (bool, error) {
	if userID <= 0 {
		return false, nil
	}
	return db.GetEngine(ctx).
		Where("business_type = ? AND business_id = ? AND initiated_by = ?", objectCode, objectID, userID).
		And(builder.In("status", odm_model.ApprovalInstanceStatusPending, odm_model.ApprovalInstanceStatusReturned, odm_model.ApprovalInstanceStatusCancelled)).
		Exist(new(odm_model.ApprovalInstance))
}
