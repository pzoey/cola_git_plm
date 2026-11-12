// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package material

import (
	"strings"
	"testing"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	"gitea.dev/services/biz/access"

	_ "gitea.dev/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	unittest.MainTest(m)
}

func TestMaterialLifecycle(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	doer := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	scope, err := access.New(ctx, doer, 3)
	require.NoError(t, err)
	fields := Fields{Name: "瓶盖", Unit: "PCS", Notes: "one\r\ntwo"}
	m, err := Create(ctx, scope, " cap-01 ", fields, "create-1")
	require.NoError(t, err)
	assert.Equal(t, "CAP-01", m.Code)
	assert.Equal(t, "one\ntwo", m.Notes)
	_, err = Create(ctx, scope, "cap-01", fields, "duplicate")
	require.ErrorIs(t, err, ErrDuplicate)
	fields.Disabled = true
	fields.Name = "新瓶盖"
	require.NoError(t, Update(ctx, scope, m.ID, m.Version, fields, "disable-1"))
	require.ErrorIs(t, Update(ctx, scope, m.ID, m.Version, fields, "stale"), ErrConflict)
	items, count, err := List(ctx, scope, ListOptions{ActiveOnly: true})
	require.NoError(t, err)
	assert.Empty(t, items)
	assert.Zero(t, count)
	items, count, err = List(ctx, scope, ListOptions{Query: "CAP"})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.EqualValues(t, 1, count)
	assert.Equal(t, "CAP-01", items[0].Code)
	assert.True(t, items[0].Disabled)
	_, err = Create(ctx, scope, "CAP-01", fields, "reuse-disabled")
	require.ErrorIs(t, err, ErrDuplicate)

	otherDoer := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 5})
	other, err := access.New(ctx, otherDoer, 6)
	require.NoError(t, err)
	_, err = Get(ctx, other, m.ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = Create(ctx, other, "CAP-01", fields, "other-org")
	require.NoError(t, err)
	member := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 4})
	memberScope, err := access.New(ctx, member, 3)
	require.NoError(t, err)
	_, err = Get(ctx, memberScope, m.ID)
	require.NoError(t, err)
	_, err = Create(ctx, memberScope, "CAP-02", fields, "denied")
	require.ErrorIs(t, err, access.ErrDenied)
}

func TestMaterialAuditFailureRollsBack(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	doer := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	scope, err := access.New(ctx, doer, 3)
	require.NoError(t, err)
	_, err = Create(ctx, scope, "ROLLBACK", Fields{Name: "瓶盖", Unit: "PCS"}, strings.Repeat("a", 65))
	require.Error(t, err)
	count, err := db.GetEngine(ctx).Where("org_id = ? AND code = ?", 3, "ROLLBACK").Count(new(biz.Material))
	require.NoError(t, err)
	assert.Zero(t, count)

	_, err = Create(ctx, scope, "BAD\nCODE", Fields{Name: "瓶盖", Unit: "PCS"}, "bad")
	require.ErrorIs(t, err, ErrInvalid)
	_, err = Create(ctx, scope, "BAD", Fields{Name: "瓶盖"}, "bad")
	require.ErrorIs(t, err, ErrInvalid)
}
