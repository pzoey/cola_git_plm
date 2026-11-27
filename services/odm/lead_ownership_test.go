// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"testing"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// insertTestOwnerLead stores a lead row directly (no approval, no
// opportunity) so tests that are not about ownership can register a
// requirement: since PRD/SDD §24.7 every new requirement needs one lead.
func insertTestOwnerLead(t *testing.T, customerID, ownerID int64) int64 {
	t.Helper()
	lead := &odm_model.Lead{
		LeadCode:   fmt.Sprintf("LEAD-TEST-%d-%d", customerID, time.Now().UnixNano()),
		Name:       "测试归属线索",
		CustomerID: customerID,
		OwnerID:    ownerID,
		Status:     odm_model.LeadStatusOpen,
		IsApproved: true,
		CreatedBy:  ownerID,
	}
	_, err := db.GetEngine(t.Context()).Insert(lead)
	require.NoError(t, err)
	return lead.ID
}

// insertTestLegacyRequirement stores a historical requirement without any
// lead link, as data written before §24.7 may be.
func insertTestLegacyRequirement(t *testing.T, customerID, categoryID, ownerID int64, code string) *odm_model.ProjectRequirement {
	t.Helper()
	version := 0
	if categoryID > 0 {
		var err error
		_, version, err = activeRequirementSchema(t.Context(), categoryID)
		require.NoError(t, err)
	}
	item := &odm_model.ProjectRequirement{
		RequirementCode:   code,
		CustomerID:        customerID,
		Title:             "历史需求 " + code,
		RequirementTypeID: categoryID,
		SchemaVersion:     version,
		ExtJSON:           "{}",
		Priority:          odm_model.RequirementPriorityNormal,
		OwnerID:           ownerID,
		Status:            odm_model.RequirementStatusOpen,
		IsApproved:        true,
		CreatedBy:         ownerID,
	}
	_, err := db.GetEngine(t.Context()).Insert(item)
	require.NoError(t, err)
	return item
}

// ownershipTestEnv is one opportunity of one customer with two leads; lead A
// follows env.Product, lead B a brand-new product without a repository.
type ownershipTestEnv struct {
	*taskTestEnv
	Customer *odm_model.Customer
	LeadA    *odm_model.Lead
	LeadB    *odm_model.Lead
}

func setupOwnershipTestEnv(t *testing.T) *ownershipTestEnv {
	t.Helper()
	ctx := t.Context()
	env := &ownershipTestEnv{taskTestEnv: setupTaskTestEnv(t)}
	require.NoError(t, SaveRequirementType(ctx, 0, "归属测试分类", "", "enabled", 0))
	env.Customer = &odm_model.Customer{CustomerCode: "OWN-CUST", CustomerName: "归属客户", Status: "enabled"}
	require.NoError(t, odm_model.CreateCustomer(ctx, env.Customer))
	env.Project.CustomerID = env.Customer.ID
	_, err := db.GetEngine(ctx).ID(env.Project.ID).Cols("customer_id").Update(env.Project)
	require.NoError(t, err)
	env.LeadA, err = CreateLead(ctx, env.Doer, LeadInput{
		Name: "线索A", CustomerID: env.Customer.ID, ProjectID: env.Project.ID,
		ProductID: env.Product.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
	})
	require.NoError(t, err)
	env.LeadB, err = CreateLead(ctx, env.Doer, LeadInput{
		Name: "线索B（全新品）", CustomerID: env.Customer.ID, ProjectID: env.Project.ID,
		OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
	})
	require.NoError(t, err)
	return env
}

// TestLeadSingleProductBinding covers T08 / §24.7: a lead binds at most one
// product, the binding cannot be changed, and one customer has one effective
// lead per product. A lead without a repository is allowed.
func TestLeadSingleProductBinding(t *testing.T) {
	env := setupOwnershipTestEnv(t)
	ctx := t.Context()
	assert.Equal(t, env.Product.ID, env.LeadA.ProductID)
	assert.Zero(t, env.LeadB.ProductID, "a brand-new product may have no repository yet")

	_, err := CreateLead(ctx, env.Doer, LeadInput{
		Name: "重复线索", CustomerID: env.Customer.ID, ProjectID: env.Project.ID,
		ProductID: env.Product.ID, OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID,
	})
	require.ErrorContains(t, err, "只能有一条有效线索")

	update := LeadInput{Name: "线索A", CustomerID: env.Customer.ID, ProjectID: env.Project.ID, ProductID: env.Product2.ID, OwnerID: env.Doer.ID}
	require.ErrorContains(t, UpdateLead(ctx, env.Doer, env.LeadA.ID, update), "不能更换")

	// Binding a product later is allowed once.
	bind := LeadInput{Name: "线索B（全新品）", CustomerID: env.Customer.ID, ProjectID: env.Project.ID, ProductID: env.Product2.ID, OwnerID: env.Doer.ID}
	require.NoError(t, UpdateLead(ctx, env.Doer, env.LeadB.ID, bind))
	saved, err := odm_model.GetLeadByID(ctx, env.LeadB.ID)
	require.NoError(t, err)
	assert.Equal(t, env.Product2.ID, saved.ProductID)

	// The product scheme lists the readable versions (branches) of the product.
	plan, err := GetLeadProductPlan(ctx, env.Doer, env.LeadA, 1, 20)
	require.NoError(t, err)
	require.True(t, plan.CanRead)
	assert.NotEmpty(t, plan.Versions)
}

// TestRequirementSingleLeadOwnership covers T01 / §24.7: a new requirement
// belongs to exactly one readable lead, takes customer and opportunity from
// it, and cannot get a second lead; one lead holds several requirements.
func TestRequirementSingleLeadOwnership(t *testing.T) {
	env := setupOwnershipTestEnv(t)
	ctx := t.Context()
	base := RequirementInput{OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID, RequirementType: "归属测试分类"}

	noLead := base
	noLead.Title = "无线索需求"
	noLead.CustomerID = env.Customer.ID
	_, err := CreateRequirement(ctx, noLead)
	require.ErrorContains(t, err, "必须归属一条线索")

	first := base
	first.Title = "包材询价"
	first.LeadID = env.LeadA.ID
	req1, err := CreateRequirement(ctx, first)
	require.NoError(t, err)
	assert.Equal(t, env.Customer.ID, req1.CustomerID)
	assert.Equal(t, env.Project.ID, req1.ProjectID)

	second := base
	second.Title = "首轮打样"
	second.LeadID = env.LeadA.ID
	req2, err := CreateRequirement(ctx, second)
	require.NoError(t, err)

	ids, err := odm_model.ListRequirementIDsByLead(ctx, env.LeadA.ID)
	require.NoError(t, err)
	assert.Equal(t, []int64{req1.ID, req2.ID}, ids, "one lead holds several independent requirements")

	require.ErrorContains(t, LinkRequirementToLead(ctx, env.Doer, req1.ID, env.LeadB.ID), "只归属一条线索")
	require.ErrorContains(t, UnlinkRequirementFromLead(ctx, env.Doer, req1.ID, env.LeadA.ID), "不能解除唯一的线索关联")

	other := &odm_model.Customer{CustomerCode: "OWN-CUST-2", CustomerName: "其他客户", Status: "enabled"}
	require.NoError(t, odm_model.CreateCustomer(ctx, other))
	mismatch := base
	mismatch.Title = "客户不一致"
	mismatch.LeadID = env.LeadA.ID
	mismatch.CustomerID = other.ID
	_, err = CreateRequirement(ctx, mismatch)
	require.ErrorContains(t, err, "同一客户")

	// A historical requirement without a lead may be assigned once.
	legacy := insertTestLegacyRequirement(t, env.Customer.ID, 0, env.Doer.ID, "REQ-OWN-LEGACY")
	require.NoError(t, LinkRequirementToLead(ctx, env.Doer, legacy.ID, env.LeadB.ID))
	require.ErrorContains(t, LinkRequirementToLead(ctx, env.Doer, legacy.ID, env.LeadA.ID), "只归属一条线索")
}

// TestOpportunityRollupThroughLeads covers T16 / §24.7: the opportunity
// requirement and task tabs roll up through its leads and show the source lead.
func TestOpportunityRollupThroughLeads(t *testing.T) {
	env := setupOwnershipTestEnv(t)
	ctx := t.Context()
	req, err := CreateRequirement(ctx, RequirementInput{
		OwnerID: env.Doer.ID, CreatedBy: env.Doer.ID, RequirementType: "归属测试分类",
		Title: "客户跟进", LeadID: env.LeadB.ID,
	})
	require.NoError(t, err)
	work, err := odm_model.GetTaskTypeByCode(ctx, odm_model.ProjectTaskTypeWork)
	require.NoError(t, err)
	task := &odm_model.ProjectTask{TaskTitle: "跟进行动项", TaskTypeID: work.ID, RequirementID: req.ID, InitiatorID: env.Doer.ID, AssigneeID: env.Doer.ID}
	require.NoError(t, CreateProjectTask(ctx, env.Doer, task))

	requirements, total, err := ListOpportunityRequirements(ctx, env.Doer, env.Project.ID, 1, 20)
	require.NoError(t, err)
	require.NotZero(t, total)
	found := false
	for _, row := range requirements {
		if row.ID == req.ID {
			found = true
			require.Len(t, row.SourceLeads, 1)
			assert.Equal(t, env.LeadB.ID, row.SourceLeads[0].ID)
		}
	}
	assert.True(t, found)

	tasks, _, err := ListOpportunityTasks(ctx, env.Doer, env.Project.ID, 1, 20)
	require.NoError(t, err)
	found = false
	for _, row := range tasks {
		if row.ID == task.ID {
			found = true
			require.Len(t, row.SourceLeads, 1)
			assert.Equal(t, env.LeadB.ID, row.SourceLeads[0].ID)
			assert.Equal(t, req.ID, row.RequirementID)
		}
	}
	assert.True(t, found)

	leadTasks, _, err := ListLeadTasks(ctx, env.Doer, env.LeadB, 1, 20)
	require.NoError(t, err)
	require.Len(t, leadTasks, 1)
	assert.Equal(t, task.ID, leadTasks[0].ID)
}
