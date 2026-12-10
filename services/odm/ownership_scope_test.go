// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"testing"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ownershipCount(t *testing.T, userID int64, code string) int64 {
	t.Helper()
	categories, err := previewOwnership(t.Context(), userID)
	require.NoError(t, err)
	for _, category := range categories {
		if category.Code == code {
			return category.Count
		}
	}
	require.FailNow(t, "category not found", code)
	return 0
}

// Only unfinished records are handed over: closed, completed and disabled
// records keep their owner, in the preview count and in the guard that the
// single and batch owner change use (Tom, 2026-12-10).
func TestOwnershipTransferCountsOnlyUnfinished(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	const owner = int64(2)
	engine := db.GetEngine(ctx)
	// Fixture rows of the same person are counted by the same rule; only the
	// rows inserted here are asserted.
	codes := []string{"customer_owner", "lead_owner", "work_item_owner", "project_owner"}
	before := map[string]int64{}
	for _, code := range codes {
		before[code] = ownershipCount(t, owner, code)
	}

	for index, status := range []string{"enabled", "disabled"} {
		_, err := engine.Insert(&odm_model.Customer{CustomerCode: "SCOPE-C" + string(rune('1'+index)), CustomerName: "范围客户", OwnerID: owner, Status: status})
		require.NoError(t, err)
	}
	leads := map[string]*odm_model.Lead{}
	for _, status := range []string{odm_model.LeadStatusOpen, odm_model.LeadStatusInProgress, odm_model.LeadStatusWon, odm_model.LeadStatusLost, odm_model.LeadStatusCancelled} {
		lead := &odm_model.Lead{LeadCode: "SCOPE-L-" + status, Name: "范围线索", OwnerID: owner, Status: status}
		_, err := engine.Insert(lead)
		require.NoError(t, err)
		leads[status] = lead
	}
	for index, status := range []string{odm_model.RequirementStatusOpen, odm_model.RequirementStatusActive, odm_model.RequirementStatusClosed} {
		_, err := engine.Insert(&odm_model.ProjectRequirement{RequirementCode: "SCOPE-W" + string(rune('1'+index)), Title: "范围事项", OwnerID: owner, Status: status})
		require.NoError(t, err)
	}
	type projectCase struct{ status, state string }
	for index, c := range []projectCase{
		{odm_model.ProjectStatusInProgress, odm_model.ProjectStateActive},
		{odm_model.ProjectStatusNotStarted, odm_model.ProjectStatePaused},
		{odm_model.ProjectStatusCompleted, odm_model.ProjectStateCompleted},
		{odm_model.ProjectStatusCancelled, odm_model.ProjectStateActive},
		{odm_model.ProjectStatusInProgress, odm_model.ProjectStateTerminated},
		{odm_model.ProjectStatusInProgress, odm_model.ProjectStateLost},
	} {
		_, err := engine.Insert(&odm_model.Project{ProjectCode: "SCOPE-P" + string(rune('1'+index)), ProjectName: "范围机会点", OwnerID: owner, ProjectStatus: c.status, ProjectState: c.state})
		require.NoError(t, err)
	}

	assert.EqualValues(t, before["customer_owner"]+1, ownershipCount(t, owner, "customer_owner"), "disabled customers keep the owner")
	assert.EqualValues(t, before["lead_owner"]+2, ownershipCount(t, owner, "lead_owner"), "won, lost and cancelled leads keep the owner")
	assert.EqualValues(t, before["work_item_owner"]+2, ownershipCount(t, owner, "work_item_owner"), "closed work items keep the owner")
	assert.EqualValues(t, before["project_owner"]+2, ownershipCount(t, owner, "project_owner"), "finished, cancelled, terminated and lost opportunities keep the owner")

	// The single and batch owner change use the same condition.
	assert.NoError(t, requireUnfinished(ctx, "odm_lead", leads[odm_model.LeadStatusOpen].ID, unfinishedOwnershipConds.Lead, finishedLeadOwnerMessage))
	assert.NoError(t, requireUnfinished(ctx, "odm_lead", leads[odm_model.LeadStatusInProgress].ID, unfinishedOwnershipConds.Lead, finishedLeadOwnerMessage))
	for _, status := range []string{odm_model.LeadStatusWon, odm_model.LeadStatusLost, odm_model.LeadStatusCancelled} {
		err := requireUnfinished(ctx, "odm_lead", leads[status].ID, unfinishedOwnershipConds.Lead, finishedLeadOwnerMessage)
		require.Error(t, err, status)
		assert.Equal(t, finishedLeadOwnerMessage, err.Error())
	}
}

// The employment status cannot be changed through the person edit entries;
// only the resignation (trusted context) may write resigned.
func TestRejectDirectEmploymentChange(t *testing.T) {
	ctx := t.Context()
	row := &odm_model.UserOrg{EmploymentStatus: orgActive}
	resigned, active, empty := orgResigned, orgActive, ""

	input := OrganizationPersonInput{EmploymentStatus: &resigned}
	require.Error(t, rejectDirectEmploymentChange(ctx, row, &input))

	input = OrganizationPersonInput{EmploymentStatus: &active}
	require.NoError(t, rejectDirectEmploymentChange(ctx, row, &input))
	assert.Nil(t, input.EmploymentStatus, "an unchanged value is ignored")

	input = OrganizationPersonInput{EmploymentStatus: &empty}
	require.NoError(t, rejectDirectEmploymentChange(ctx, row, &input))
	assert.Nil(t, input.EmploymentStatus)

	row.EmploymentStatus = orgResigned
	input = OrganizationPersonInput{EmploymentStatus: &active}
	require.Error(t, rejectDirectEmploymentChange(ctx, row, &input), "no direct way back to employed")

	input = OrganizationPersonInput{EmploymentStatus: &resigned}
	require.NoError(t, rejectDirectEmploymentChange(withTrustedResignation(ctx), &odm_model.UserOrg{EmploymentStatus: orgActive}, &input))
	require.NotNil(t, input.EmploymentStatus, "the resignation keeps the value")
}
