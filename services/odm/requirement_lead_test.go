// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/require"
)

// TestRequirementLeadSingleOwnership covers T01 and PRD/SDD §24.7: a lead
// must belong to an opportunity, its brand must belong to the opportunity's
// customer, the product brief is stored on the lead, and a requirement
// belongs to exactly one lead of the same customer. Requirements without a
// lead (historical data) can be assigned once; the only link cannot be
// removed.
func TestRequirementLeadSingleOwnership(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()

	customerA := &odm_model.Customer{CustomerCode: "T01-CUST-A", CustomerName: "T01客户A", Status: "enabled"}
	require.NoError(t, odm_model.CreateCustomer(ctx, customerA))
	customerB := &odm_model.Customer{CustomerCode: "T01-CUST-B", CustomerName: "T01客户B", Status: "enabled"}
	require.NoError(t, odm_model.CreateCustomer(ctx, customerB))
	_, err := db.GetEngine(ctx).ID(env.Project.ID).Cols("customer_id").Update(&odm_model.Project{CustomerID: customerA.ID})
	require.NoError(t, err)

	brandB := &odm_model.Brand{CustomerID: customerB.ID, BrandName: "T01品牌B", Status: "enabled", IsApproved: true}
	_, err = db.GetEngine(ctx).Insert(brandB)
	require.NoError(t, err)

	// Historical requirements without a lead.
	req1 := insertTestLegacyRequirement(t, customerA.ID, 0, env.Doer.ID, "REQ-T01-1")
	req2 := insertTestLegacyRequirement(t, customerA.ID, 0, env.Doer.ID, "REQ-T01-2")
	reqB := insertTestLegacyRequirement(t, customerB.ID, 0, env.Doer.ID, "REQ-T01-B")

	base := LeadInput{Name: "T01线索", CustomerID: customerA.ID, OwnerID: env.Doer.ID}
	_, err = CreateLead(ctx, env.Doer, base)
	require.ErrorContains(t, err, "请选择所属机会点")

	withBrand := base
	withBrand.ProjectID = env.Project.ID
	withBrand.BrandID = brandB.ID
	_, err = CreateLead(ctx, env.Doer, withBrand)
	require.ErrorContains(t, err, "所选品牌不属于该机会点的客户")

	input := base
	input.ProjectID = env.Project.ID
	input.RequirementID = req1.ID
	input.LeadBriefInput = LeadBriefInput{ProductForm: " 乳液 ", TargetMarket: "东南亚", WhyChooseUs: "交期稳定"}
	lead, err := CreateLead(ctx, env.Doer, input)
	require.NoError(t, err)
	require.NotZero(t, lead.ID)

	saved, err := odm_model.GetLeadByID(ctx, lead.ID)
	require.NoError(t, err)
	require.Equal(t, "乳液", saved.ProductForm)
	require.Equal(t, "东南亚", saved.TargetMarket)
	require.Equal(t, "交期稳定", saved.WhyChooseUs)
	require.Zero(t, saved.RequirementID, "the deprecated column is no longer written")

	ids, err := odm_model.ListRequirementIDsByLead(ctx, lead.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{req1.ID}, ids)

	require.NoError(t, LinkRequirementToLead(ctx, env.Doer, req2.ID, lead.ID))
	require.ErrorContains(t, LinkRequirementToLead(ctx, env.Doer, req2.ID, lead.ID), "该需求已关联此线索")
	require.Error(t, LinkRequirementToLead(ctx, env.Doer, reqB.ID, lead.ID), "links must stay within one customer")

	other := base
	other.Name = "T01线索二"
	other.ProjectID = env.Project.ID
	lead2, err := CreateLead(ctx, env.Doer, other)
	require.NoError(t, err)
	require.ErrorContains(t, LinkRequirementToLead(ctx, env.Doer, req2.ID, lead2.ID), "只归属一条线索")

	leadIDs, err := odm_model.ListLeadIDsByRequirement(ctx, req2.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{lead.ID}, leadIDs)

	require.ErrorContains(t, UnlinkRequirementFromLead(ctx, env.Doer, req1.ID, lead.ID), "不能解除唯一的线索关联")
	require.ErrorContains(t, UnlinkRequirementFromLead(ctx, env.Doer, req1.ID, lead2.ID), "该需求与线索没有关联")

	// A historical requirement with two links may drop the extra one.
	_, err = odm_model.InsertRequirementLead(ctx, req1.ID, lead2.ID, env.Doer.ID)
	require.NoError(t, err)
	require.NoError(t, UnlinkRequirementFromLead(ctx, env.Doer, req1.ID, lead2.ID))
	ids, err = odm_model.ListRequirementIDsByLead(ctx, lead.ID)
	require.NoError(t, err)
	require.Equal(t, []int64{req1.ID, req2.ID}, ids)

	update := input
	update.ProjectID = 0
	require.ErrorContains(t, UpdateLead(ctx, env.Doer, lead.ID, update), "请选择所属机会点")
}
