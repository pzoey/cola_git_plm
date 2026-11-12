// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package access

import (
	"testing"

	"gitea.dev/models/db"
	"gitea.dev/models/organization"
	"gitea.dev/models/perm"
	access_model "gitea.dev/models/perm/access"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unit"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"

	_ "gitea.dev/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	unittest.MainTest(m)
}

func TestEnterpriseAccess(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	doer := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 4})
	scope, err := New(ctx, doer, 3)
	require.NoError(t, err)
	require.NoError(t, scope.RequireMasterData(ctx, false))
	require.ErrorIs(t, scope.RequireMasterData(ctx, true), ErrDenied)
	_, err = scope.RequireRepository(ctx, 1, unit.TypeCode, perm.AccessModeRead)
	require.ErrorIs(t, err, ErrDenied)
	_, err = New(ctx, nil, 3)
	require.ErrorIs(t, err, ErrDenied)
	_, err = New(ctx, doer, 2)
	require.ErrorIs(t, err, ErrDenied)
	other, err := New(ctx, doer, 6)
	require.NoError(t, err)
	require.ErrorIs(t, other.RequireMasterData(ctx, false), ErrDenied)

	owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
	ownerScope, err := New(ctx, owner, 3)
	require.NoError(t, err)
	require.NoError(t, ownerScope.RequireMasterData(ctx, true))
	_, err = db.GetEngine(ctx).Where("uid = ? AND org_id = ?", doer.ID, 3).Delete(new(organization.OrgUser))
	require.NoError(t, err)
	require.ErrorIs(t, scope.RequireMasterData(ctx, false), ErrDenied)
}

func TestUnitQueryAndRevocation(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	doer := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 4})
	repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: 3})
	require.NoError(t, db.TruncateBeans(ctx, new(organization.Team), new(organization.TeamUser), new(organization.TeamRepo), new(organization.TeamUnit), new(access_model.Access), new(repo_model.Collaboration)))
	team := &organization.Team{OrgID: 3, LowerName: "business-test", Name: "business-test"}
	require.NoError(t, db.Insert(ctx, team))
	require.NoError(t, db.Insert(ctx, &organization.TeamUser{OrgID: 3, TeamID: team.ID, UID: doer.ID}))
	require.NoError(t, db.Insert(ctx, &organization.TeamRepo{OrgID: 3, TeamID: team.ID, RepoID: repo.ID}))
	require.NoError(t, db.Insert(ctx, &organization.TeamUnit{OrgID: 3, TeamID: team.ID, Type: unit.TypeIssues, AccessMode: perm.AccessModeRead}))
	scope, err := New(ctx, doer, 3)
	require.NoError(t, err)
	_, err = scope.RequireRepository(ctx, repo.ID, unit.TypeIssues, perm.AccessModeRead)
	require.NoError(t, err)
	_, err = scope.RequireRepository(ctx, repo.ID, unit.TypeCode, perm.AccessModeRead)
	require.ErrorIs(t, err, ErrDenied)
	issues, err := scope.Query(ctx, unit.TypeIssues)
	require.NoError(t, err)
	assert.Contains(t, issues.RepositoryIDs(), repo.ID)
	code, err := scope.Query(ctx, unit.TypeCode)
	require.NoError(t, err)
	assert.NotContains(t, code.RepositoryIDs(), repo.ID)

	_, err = db.GetEngine(ctx).Where("team_id = ?", team.ID).Cols("type").Update(&organization.TeamUnit{Type: unit.TypeCode})
	require.NoError(t, err)
	_, err = scope.RequireRepository(ctx, repo.ID, unit.TypeIssues, perm.AccessModeRead)
	require.ErrorIs(t, err, ErrDenied)
	_, err = scope.RequireRepository(ctx, repo.ID, unit.TypeCode, perm.AccessModeRead)
	require.NoError(t, err)
	_, err = scope.RequireRepository(ctx, repo.ID, unit.TypePullRequests, perm.AccessModeRead)
	require.ErrorIs(t, err, ErrDenied)

	token := *doer
	token.ExtDoerData = user_model.NewTokenExtDoerData(user_model.CredentialAccessToken, 1, "public-only,read:repository")
	tokenScope, err := New(ctx, &token, 3)
	require.NoError(t, err)
	_, err = tokenScope.RequireRepository(ctx, repo.ID, unit.TypeCode, perm.AccessModeRead)
	require.ErrorIs(t, err, ErrDenied)
	require.ErrorIs(t, tokenScope.RequireMasterData(ctx, false), ErrDenied)
}

func TestQuerySpecCountAndRows(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	type row struct {
		ID     int64 `xorm:"pk autoincr"`
		OrgID  int64
		RepoID int64
	}
	require.NoError(t, db.GetEngine(ctx).Sync(new(row)))
	require.NoError(t, db.Insert(ctx, &row{OrgID: 3, RepoID: 3}, &row{OrgID: 6, RepoID: 3}, &row{OrgID: 3, RepoID: 4}))
	spec := QuerySpec{orgID: 3, repoIDs: []int64{3}}
	ids := spec.RepositoryIDs()
	ids[0] = 4
	var rows []row
	require.NoError(t, db.GetEngine(ctx).Where(spec.ToConds()).Find(&rows))
	count, err := db.GetEngine(ctx).Where(spec.ToConds()).Count(new(row))
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.EqualValues(t, len(rows), count)
	count, err = db.GetEngine(ctx).Where(QuerySpec{}.ToConds()).Count(new(row))
	require.NoError(t, err)
	assert.Zero(t, count)
}
