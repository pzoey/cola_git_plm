// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// leadRequirementLinks is the audit snapshot of a lead's requirement links.
type leadRequirementLinks struct {
	LinkedRequirementIDs string `json:"linked_work_item_ids"`
}

// requirementLeadLinks is the audit snapshot of a requirement's lead links.
type requirementLeadLinks struct {
	LinkedLeadIDs string `json:"linked_lead_ids"`
}

func joinIDs(ids []int64) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.FormatInt(id, 10))
	}
	return strings.Join(parts, ",")
}

// ensureRequirementLinkable checks that the requirement exists and is readable.
func ensureRequirementLinkable(ctx context.Context, doer *user_model.User, requirementID int64) error {
	requirement, err := odm_model.GetProjectRequirementByID(ctx, requirementID)
	if err != nil {
		return fmt.Errorf("关联工作事项无效：%w", err)
	}
	return EnsureCanReadRequirement(ctx, doer, requirement)
}

// loadLinkPair loads both sides of a link and checks permission, approval
// state and customer consistency.
func loadLinkPair(ctx context.Context, doer *user_model.User, requirementID, leadID int64) (*odm_model.ProjectRequirement, *odm_model.Lead, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, nil, fmt.Errorf("请先登录")
	}
	if requirementID <= 0 || leadID <= 0 {
		return nil, nil, fmt.Errorf("需求或线索参数无效")
	}
	if err := EnsureBusinessWritable(ctx, "requirement", requirementID); err != nil {
		return nil, nil, err
	}
	if err := EnsureBusinessWritable(ctx, "lead", leadID); err != nil {
		return nil, nil, err
	}
	lead, err := GetReadableLead(ctx, doer, leadID)
	if err != nil {
		return nil, nil, err
	}
	requirement, err := odm_model.GetProjectRequirementByID(ctx, requirementID)
	if err != nil {
		return nil, nil, fmt.Errorf("关联工作事项无效：%w", err)
	}
	if err := EnsureCanReadRequirement(ctx, doer, requirement); err != nil {
		return nil, nil, err
	}
	if requirement.CustomerID != lead.CustomerID {
		return nil, nil, fmt.Errorf("需求和线索必须属于同一客户")
	}
	return requirement, lead, nil
}

// recordRequirementLinkChange writes the before/after link lists on both the
// lead and the requirement history.
func recordRequirementLinkChange(ctx context.Context, doer *user_model.User, requirementID, leadID int64, leadBefore, requirementBefore []int64) error {
	leadAfter, err := odm_model.ListRequirementIDsByLead(ctx, leadID)
	if err != nil {
		return err
	}
	requirementAfter, err := odm_model.ListLeadIDsByRequirement(ctx, requirementID)
	if err != nil {
		return err
	}
	traceID := NewApprovalTraceID()
	if err := RecordBusinessChange(ctx, BusinessChangeRequest{
		BusinessType: "lead",
		BusinessID:   leadID,
		Operation:    odm_model.BusinessChangeUpdate,
		Operator:     doer,
		TraceID:      traceID,
		Before:       leadRequirementLinks{LinkedRequirementIDs: joinIDs(leadBefore)},
		After:        leadRequirementLinks{LinkedRequirementIDs: joinIDs(leadAfter)},
	}); err != nil {
		return err
	}
	return RecordBusinessChange(ctx, BusinessChangeRequest{
		BusinessType: "requirement",
		BusinessID:   requirementID,
		Operation:    odm_model.BusinessChangeUpdate,
		Operator:     doer,
		TraceID:      traceID,
		Before:       requirementLeadLinks{LinkedLeadIDs: joinIDs(requirementBefore)},
		After:        requirementLeadLinks{LinkedLeadIDs: joinIDs(requirementAfter)},
	})
}

// LinkRequirementToLead assigns a lead of the same customer to a requirement
// that has no lead yet (a historical requirement). Since PRD/SDD §24.7 a
// requirement belongs to one lead only, so a second link is rejected. The
// requirement row is locked first, so concurrent writers cannot add two links.
func LinkRequirementToLead(ctx context.Context, doer *user_model.User, requirementID, leadID int64) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		_, lead, err := loadLinkPair(ctx, doer, requirementID, leadID)
		if err != nil {
			return err
		}
		if err := ensureLeadReviewSettled(ctx, lead); err != nil {
			return err
		}
		if err := odm_model.LockRequirementForOwnership(ctx, requirementID); err != nil {
			return err
		}
		existing, err := odm_model.GetRequirementLead(ctx, requirementID, leadID)
		if err != nil {
			return err
		}
		if existing != nil {
			return fmt.Errorf("该工作事项已关联此线索")
		}
		requirementBefore, err := odm_model.ListLeadIDsByRequirement(ctx, requirementID)
		if err != nil {
			return err
		}
		if len(requirementBefore) > 0 {
			return fmt.Errorf("每条需求只归属一条线索，该工作事项已归属其他线索")
		}
		leadBefore, err := odm_model.ListRequirementIDsByLead(ctx, leadID)
		if err != nil {
			return err
		}
		if _, err := odm_model.InsertRequirementLead(ctx, requirementID, leadID, doer.ID); err != nil {
			return err
		}
		return recordRequirementLinkChange(ctx, doer, requirementID, leadID, leadBefore, requirementBefore)
	})
}

// UnlinkRequirementFromLead removes one link of a historical requirement that
// is linked to several leads (manual confirmation of its owner). A link that
// would leave the requirement without a lead is rejected (PRD/SDD §24.7).
func UnlinkRequirementFromLead(ctx context.Context, doer *user_model.User, requirementID, leadID int64) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		if _, _, err := loadLinkPair(ctx, doer, requirementID, leadID); err != nil {
			return err
		}
		if err := odm_model.LockRequirementForOwnership(ctx, requirementID); err != nil {
			return err
		}
		leadBefore, err := odm_model.ListRequirementIDsByLead(ctx, leadID)
		if err != nil {
			return err
		}
		requirementBefore, err := odm_model.ListLeadIDsByRequirement(ctx, requirementID)
		if err != nil {
			return err
		}
		linked := false
		for _, id := range requirementBefore {
			linked = linked || id == leadID
		}
		if !linked {
			return fmt.Errorf("该工作事项与线索没有关联")
		}
		if len(requirementBefore) <= 1 {
			return fmt.Errorf("需求必须归属一条线索，不能解除唯一的线索关联")
		}
		removed, err := odm_model.DeleteRequirementLead(ctx, requirementID, leadID)
		if err != nil {
			return err
		}
		if !removed {
			return fmt.Errorf("该工作事项与线索没有关联")
		}
		return recordRequirementLinkChange(ctx, doer, requirementID, leadID, leadBefore, requirementBefore)
	})
}

// ListLinkableLeadsForRequirement returns readable leads of the requirement's
// customer for the owner picker on the requirement page. Only a requirement
// without any lead may still be assigned one; otherwise the list is empty.
func ListLinkableLeadsForRequirement(ctx context.Context, doer *user_model.User, requirement *odm_model.ProjectRequirement) ([]*odm_model.Lead, error) {
	if requirement == nil {
		return nil, nil
	}
	linked, err := odm_model.ListLeadIDsByRequirement(ctx, requirement.ID)
	if err != nil {
		return nil, err
	}
	if len(linked) > 0 {
		return []*odm_model.Lead{}, nil
	}
	leads, _, err := ListLeadsForUser(ctx, doer, odm_model.LeadListOptions{CustomerID: requirement.CustomerID, Page: 1, PageSize: 1000})
	if err != nil {
		return nil, err
	}
	return leads, nil
}

// ListLinkableRequirementsForLead returns readable requirements of the lead's
// customer that have no lead yet, for the assign picker on the lead page.
func ListLinkableRequirementsForLead(ctx context.Context, doer *user_model.User, lead *odm_model.Lead) ([]*odm_model.ProjectRequirement, error) {
	if lead == nil {
		return nil, nil
	}
	requirements, _, err := ListProjectRequirementsForUser(ctx, doer, odm_model.RequirementListOptions{CustomerID: lead.CustomerID, WithoutLead: true, Page: 1, PageSize: 1000})
	if err != nil {
		return nil, err
	}
	return requirements, nil
}
