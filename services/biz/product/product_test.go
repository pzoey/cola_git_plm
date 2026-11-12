// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package product

import (
	"strings"
	"testing"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	"gitea.dev/models/organization"
	access_model "gitea.dev/models/perm/access"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unit"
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

func TestProductRegistry(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	scope, err := access.New(ctx, owner, 3)
	require.NoError(t, err)
	items, count, err := List(ctx, scope, ListOptions{})
	require.NoError(t, err)
	assert.Empty(t, items, "ordinary repositories are not products")
	assert.Zero(t, count)
	fields := Fields{Name: "标准口红", Category: "彩妆", OwnerID: owner.ID}
	p, err := Register(ctx, scope, 3, " lip-001 ", fields, "register")
	require.NoError(t, err)
	assert.Equal(t, "LIP-001", p.Code)
	_, err = Register(ctx, scope, 3, "LIP-002", fields, "repeat-repo")
	require.ErrorIs(t, err, ErrDuplicate)
	_, err = Register(ctx, scope, 5, "LIP-001", fields, "repeat-code")
	require.ErrorIs(t, err, ErrDuplicate)
	_, err = Register(ctx, scope, 1, "OTHER", fields, "foreign-repo")
	require.ErrorIs(t, err, access.ErrDenied)
	_, err = Register(ctx, scope, 5, "INVALID", Fields{Name: "x", OwnerID: 5}, "foreign-owner")
	require.ErrorIs(t, err, ErrInvalid)
	require.NoError(t, db.Insert(ctx, &biz.Product{OrgID: 3, RepoID: 5, Code: "HIDDEN", Name: "secret", OwnerID: 2, Version: 1}))
	member := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 4})
	memberScope, err := access.New(ctx, member, 3)
	require.NoError(t, err)
	items, count, err = List(ctx, memberScope, ListOptions{Query: "口红"})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.EqualValues(t, 1, count)
	items, count, err = List(ctx, memberScope, ListOptions{ListOptions: db.ListOptions{Page: 1, PageSize: 1}})
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.EqualValues(t, 1, count)
	assert.Equal(t, p.ID, items[0].ID)
	items, count, err = List(ctx, memberScope, ListOptions{Query: "HIDDEN"})
	require.NoError(t, err)
	assert.Empty(t, items)
	assert.Zero(t, count, "search count must not disclose private products")
	_, err = Register(ctx, memberScope, 32, "DENIED", fields, "member-write")
	require.ErrorIs(t, err, access.ErrDenied)
	fields.Name = "新名称"
	require.NoError(t, Update(ctx, scope, p.ID, p.Version, fields, "rename"))
	require.ErrorIs(t, Update(ctx, scope, p.ID, p.Version, fields, "stale"), ErrConflict)
	saved, repo, err := Get(ctx, scope, p.ID)
	require.NoError(t, err)
	assert.Equal(t, "新名称", saved.Name)
	assert.Equal(t, "LIP-001", saved.Code)
	assert.Equal(t, "repo3", repo.Name, "directory edits must not silently rename repositories or change Git snapshots")
	require.NoError(t, repo_model.UpdateRepositoryColsNoAutoTime(ctx, &repo_model.Repository{ID: 3, Name: "renamed", LowerName: "renamed"}, "name", "lower_name"))
	_, repo, err = Get(ctx, memberScope, p.ID)
	require.NoError(t, err)
	assert.Equal(t, "renamed", repo.Name)
	require.NoError(t, db.DeleteByIDs[organization.TeamUser](ctx, 3))
	_, err = db.GetEngine(ctx).Where("user_id = ? AND repo_id = ?", member.ID, 3).Delete(new(access_model.Access))
	require.NoError(t, err)
	_, _, err = Get(ctx, memberScope, p.ID)
	require.ErrorIs(t, err, access.ErrDenied)
}

func TestProductAuditAndVisibility(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	scope, err := access.New(ctx, owner, 3)
	require.NoError(t, err)
	fields := Fields{Name: "product", OwnerID: 2}
	_, err = Register(ctx, scope, 3, "ROLLBACK", fields, strings.Repeat("x", 65))
	require.Error(t, err)
	unittest.AssertNotExistsBean(t, &biz.Product{OrgID: 3})
	p, err := Register(ctx, scope, 3, "OK", fields, "ok")
	require.NoError(t, err)
	fields.Name = "rollback edit"
	require.Error(t, Update(ctx, scope, p.ID, p.Version, fields, strings.Repeat("x", 65)))
	saved, _, err := Get(ctx, scope, p.ID)
	require.NoError(t, err)
	assert.Equal(t, "product", saved.Name)
	assert.EqualValues(t, 1, saved.Version)
	candidates, err := Candidates(ctx, scope)
	require.NoError(t, err)
	for _, repo := range candidates {
		assert.NotEqualValues(t, 3, repo.ID)
	}
	member := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 4})
	memberScope, err := access.New(ctx, member, 3)
	require.NoError(t, err)
	_, err = db.GetEngine(ctx).Where("repo_id = ? AND type = ?", 3, unit.TypeCode).Delete(new(repo_model.RepoUnit))
	require.NoError(t, err)
	items, count, err := List(ctx, memberScope, ListOptions{})
	require.NoError(t, err)
	assert.Empty(t, items)
	assert.Zero(t, count)
	_, _, err = Get(ctx, memberScope, p.ID)
	require.ErrorIs(t, err, access.ErrDenied)
	otherOwner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 5})
	other, err := access.New(ctx, otherOwner, 6)
	require.NoError(t, err)
	_, _, err = Get(ctx, other, p.ID)
	require.ErrorIs(t, err, ErrNotFound)
}
