// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package composition

import (
	"testing"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	schema "gitea.dev/modules/biz/composition"
	"gitea.dev/services/biz/access"

	_ "gitea.dev/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) { unittest.MainTest(m) }

func TestCompositionReferencePolicy(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	scope, err := access.New(ctx, owner, 3)
	require.NoError(t, err)
	require.NoError(t, db.Insert(ctx, &biz.Material{OrgID: 3, Code: "ACTIVE", Name: "Current master name", Unit: "pcs", Version: 1}, &biz.Material{OrgID: 3, Code: "OLD", Name: "Changed master name", Unit: "kg", Disabled: true, Version: 2}, &biz.Material{OrgID: 6, Code: "FOREIGN", Name: "Private", Unit: "pcs", Version: 1}))
	old := schema.Row{LineID: "L1", MaterialCode: "OLD", MaterialName: "Historical name", Specification: "old specification", Quantity: "1", Unit: "pcs"}
	preview, err := FromRows(ctx, scope, []schema.Row{old}, []schema.Row{old})
	require.NoError(t, err)
	require.Len(t, preview.Warnings, 1)
	assert.Equal(t, "Historical name", preview.Rows[0].MaterialName)
	assert.Equal(t, "pcs", preview.Rows[0].Unit)
	assert.Empty(t, preview.Changes)
	_, err = FromRows(ctx, scope, nil, []schema.Row{old})
	require.ErrorIs(t, err, schema.ErrInvalid)
	changed := old
	changed.Note = "edited"
	_, err = FromRows(ctx, scope, []schema.Row{old}, []schema.Row{changed})
	require.ErrorIs(t, err, schema.ErrInvalid)
	changed = old
	changed.LineID = "L2"
	_, err = FromRows(ctx, scope, []schema.Row{old}, []schema.Row{changed})
	require.ErrorIs(t, err, schema.ErrInvalid)
	changed = old
	changed.MaterialCode = "FOREIGN"
	_, err = FromRows(ctx, scope, nil, []schema.Row{changed})
	require.ErrorIs(t, err, schema.ErrInvalid)
	changed.MaterialCode = "MISSING"
	_, err = FromRows(ctx, scope, nil, []schema.Row{changed})
	require.ErrorIs(t, err, schema.ErrInvalid)
	changed.MaterialCode = "ACTIVE"
	preview, err = FromRows(ctx, scope, nil, []schema.Row{changed})
	require.NoError(t, err)
	assert.Empty(t, preview.Warnings)
	fromCSV, err := FromCSV(ctx, scope, nil, preview.CSV)
	require.NoError(t, err)
	assert.Equal(t, preview, fromCSV)
	otherOwner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 5})
	other, err := access.New(ctx, otherOwner, 6)
	require.NoError(t, err)
	_, err = FromCSV(ctx, other, nil, preview.CSV)
	require.ErrorIs(t, err, schema.ErrInvalid)
}
