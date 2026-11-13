// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package sop

import (
	"testing"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	sop_catalog "gitea.dev/modules/biz/sop"
	"gitea.dev/services/biz/access"

	_ "gitea.dev/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	unittest.MainTest(m)
}

func TestSOPPreviewAndConfiguration(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	scope, err := access.New(ctx, owner, 3)
	require.NoError(t, err)
	first, err := Preview(ctx, scope, "NEW_PRODUCT")
	require.NoError(t, err)
	assert.False(t, first.RequiresBaseline)
	custom, err := Preview(ctx, scope, "CUSTOMIZE_PRODUCT")
	require.NoError(t, err)
	assert.True(t, custom.RequiresBaseline)
	count, err := db.GetEngine(ctx).Count(new(biz.IssueType))
	require.NoError(t, err)
	assert.Zero(t, count, "preview must not persist defaults")
	fields := TypeFields{Name: "配方验证", TemplatePath: ".gitea/ISSUE_TEMPLATE/formula.yaml", DefaultDescription: "请附样品验证记录"}
	require.NoError(t, UpdateType(ctx, scope, "FORMULA_SAMPLE", 0, fields))
	require.NoError(t, Initialize(ctx, scope))
	require.NoError(t, Initialize(ctx, scope))
	count, err = db.GetEngine(ctx).Where("org_id = ?", 3).Count(new(biz.IssueType))
	require.NoError(t, err)
	assert.EqualValues(t, len(sop_catalog.IssueTypes()), count)
	updated, err := Preview(ctx, scope, "NEW_PRODUCT")
	require.NoError(t, err)
	assert.Equal(t, "配方验证", updated.Stages[1].Items[0].TypeName)
	assert.Equal(t, "请附样品验证记录", updated.Stages[1].Items[0].Description)
	assert.Equal(t, "配方打样", first.Stages[1].Items[0].TypeName, "previous snapshot must remain unchanged")
	fields.Disabled = true
	require.NoError(t, UpdateType(ctx, scope, "FORMULA_SAMPLE", 1, fields))
	require.ErrorIs(t, UpdateType(ctx, scope, "FORMULA_SAMPLE", 1, fields), ErrConflict)
	updated, err = Preview(ctx, scope, "NEW_PRODUCT")
	require.NoError(t, err)
	require.Len(t, updated.Stages[1].Items, 1)
	require.NoError(t, UpdateType(ctx, scope, "RELEASE", 1, TypeFields{Name: "发布", Disabled: true}))
	_, err = Preview(ctx, scope, "NEW_PRODUCT")
	require.ErrorIs(t, err, ErrRequiredTypeDisabled)

	member := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 4})
	memberScope, err := access.New(ctx, member, 3)
	require.NoError(t, err)
	require.ErrorIs(t, Initialize(ctx, memberScope), access.ErrDenied)
	other, err := access.New(ctx, owner, 6)
	require.NoError(t, err)
	_, err = Types(ctx, other)
	require.ErrorIs(t, err, access.ErrDenied)
}

func TestSOPTypeRejectsUnknownAndUnsafeMapping(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	scope, err := access.New(ctx, owner, 3)
	require.NoError(t, err)
	require.ErrorIs(t, UpdateType(ctx, scope, "CUSTOM_TYPE", 0, TypeFields{Name: "自定义"}), ErrInvalid)
	require.ErrorIs(t, UpdateType(ctx, scope, "RELEASE", 0, TypeFields{Name: "发布", TemplatePath: ".gitea/ISSUE_TEMPLATE/../../app.ini"}), ErrInvalid)
	require.ErrorIs(t, UpdateType(ctx, scope, "RELEASE", 0, TypeFields{Name: "发布", TemplatePath: "https://untrusted.example/template"}), ErrInvalid)
	_, err = Preview(ctx, scope, "UNAPPROVED_TEMPLATE")
	require.Error(t, err)
}
