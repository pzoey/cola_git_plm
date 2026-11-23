// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"gitea.dev/modelmigration/migrationtest"
	"github.com/stretchr/testify/require"
	"testing"
)

type legacyRequirementV389 struct {
	ID          int64  `xorm:"pk autoincr"`
	Description string `xorm:"TEXT"`
}

func (legacyRequirementV389) TableName() string { return "odm_project_requirement" }

func TestAddODMRequirementContent(t *testing.T) {
	x, cleanup := migrationtest.PrepareTestEnv(t, 0, new(legacyRequirementV389))
	defer cleanup()
	if x == nil || t.Failed() {
		return
	}
	legacy := &legacyRequirementV389{Description: "<零件>\n历史普通文本"}
	_, err := x.Insert(legacy)
	require.NoError(t, err)
	require.NoError(t, AddODMRequirementContent(t.Context(), x))
	rows, err := x.Query("SELECT description, description_format FROM odm_project_requirement")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, legacy.Description, string(rows[0]["description"]))
	require.Equal(t, "plain", string(rows[0]["description_format"]))
	_, err = x.Exec("UPDATE odm_project_requirement SET description_format = 'html' WHERE id = ?", legacy.ID)
	require.NoError(t, err)
	file := &requirementAttachmentV389{RequirementID: legacy.ID, UUID: "ee718c18-45c5-4c23-a326-f8d563308753", Name: "需求说明.txt", Size: 42, UploaderID: 1}
	_, err = x.Insert(file)
	require.NoError(t, err)
	require.NoError(t, AddODMRequirementContent(t.Context(), x), "migration is retryable")
	rows, err = x.Query("SELECT description, description_format FROM odm_project_requirement")
	require.NoError(t, err)
	require.Equal(t, legacy.Description, string(rows[0]["description"]))
	require.Equal(t, "html", string(rows[0]["description_format"]))
	count, err := x.Count(new(requirementAttachmentV389))
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	_, err = x.Insert(&requirementAttachmentV389{RequirementID: legacy.ID, UUID: file.UUID, Name: "duplicate.txt", Size: 1, UploaderID: 1})
	require.Error(t, err, "storage UUID must be unique")
}
