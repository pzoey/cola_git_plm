// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"

	odm_model "gitea.dev/models/odm"
)

// BusinessApprovalView is the approval state shown on a business detail page.
// It is read from the approval flow itself (the newest instance of the
// record); IsApproved stays the record's effectiveness flag.
type BusinessApprovalView struct {
	InstanceID int64
	Status     string
	Label      string
}

// BusinessApprovalStatus reads the newest approval instance of the record.
// A record that never entered a flow is shown as 已生效 when effective.
func BusinessApprovalStatus(ctx context.Context, businessType string, businessID int64, isApproved bool) (*BusinessApprovalView, error) {
	instance, err := odm_model.GetLatestApprovalInstanceByBusiness(ctx, businessType, businessID)
	if err != nil {
		return nil, err
	}
	if instance == nil {
		if isApproved {
			return &BusinessApprovalView{Label: "无需审批（已生效）"}, nil
		}
		return &BusinessApprovalView{Label: "未生效（无审批记录）"}, nil
	}
	view := &BusinessApprovalView{InstanceID: instance.ID, Status: instance.Status}
	switch instance.Status {
	case odm_model.ApprovalInstanceStatusPending:
		view.Label = "待审批"
	case odm_model.ApprovalInstanceStatusApproved:
		view.Label = "审批通过"
	case odm_model.ApprovalInstanceStatusReturned:
		view.Label = "已退回"
	case odm_model.ApprovalInstanceStatusCancelled:
		view.Label = "已取消"
	default:
		view.Label = instance.Status
	}
	return view, nil
}
