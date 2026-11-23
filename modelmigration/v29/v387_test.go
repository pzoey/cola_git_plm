// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"testing"

	"gitea.dev/modelmigration/migrationtest"
	"github.com/stretchr/testify/require"
)

type legacyRequirementV387 struct {
	ID              int64  `xorm:"pk autoincr"`
	RequirementType string `xorm:"VARCHAR(100)"`
}

func (legacyRequirementV387) TableName() string { return "odm_project_requirement" }

func TestAddODMRequirementTypes(t *testing.T) {
	x, cleanup := migrationtest.PrepareTestEnv(t, 0, new(legacyRequirementV387))
	defer cleanup()
	if x == nil || t.Failed() {
		return
	}
	_, err := x.Insert(&legacyRequirementV387{RequirementType: "历史手填类型"})
	require.NoError(t, err)
	require.NoError(t, AddODMRequirementTypes(t.Context(), x))
	require.NoError(t, AddODMRequirementTypes(t.Context(), x), "migration must tolerate retry")
	rows, err := x.Query("SELECT requirement_type FROM odm_project_requirement WHERE id = 1")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "历史手填类型", string(rows[0]["requirement_type"]))
	_, err = x.Insert(&requirementTypeV387{Name: "新品开发", Status: "enabled", SortOrder: 10})
	require.NoError(t, err)
}
