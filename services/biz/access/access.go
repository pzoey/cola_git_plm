// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package access

import (
	"context"
	"errors"
	"slices"

	"gitea.dev/models/db"
	"gitea.dev/models/organization"
	"gitea.dev/models/perm"
	access_model "gitea.dev/models/perm/access"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unit"
	user_model "gitea.dev/models/user"

	"xorm.io/builder"
)

var ErrDenied = errors.New("business resource is not accessible")

type Context struct {
	orgID int64
	doer  *user_model.User
}

func New(ctx context.Context, doer *user_model.User, orgID int64) (*Context, error) {
	if doer == nil || doer.ID <= 0 || !doer.IsActive || doer.IsOrganization() || orgID <= 0 {
		return nil, ErrDenied
	}
	org, err := user_model.GetUserByID(ctx, orgID)
	if user_model.IsErrUserNotExist(err) {
		return nil, ErrDenied
	} else if err != nil {
		return nil, err
	}
	if !org.IsOrganization() {
		return nil, ErrDenied
	}
	return &Context{orgID: orgID, doer: doer}, nil
}

func (c *Context) OrganizationID() int64 {
	return c.orgID
}

func (c *Context) Actor() *user_model.User {
	return c.doer
}

func (c *Context) RequireMasterData(ctx context.Context, write bool) error {
	// Repository-scoped credentials do not grant enterprise master-data access.
	if c == nil || c.doer == nil || c.doer.ExtDoerData != nil {
		return ErrDenied
	}
	member, err := organization.IsOrganizationMember(ctx, c.orgID, c.doer.ID)
	if err != nil {
		return err
	}
	if !member {
		return ErrDenied
	}
	if write {
		owner, err := organization.IsOrganizationOwner(ctx, c.orgID, c.doer.ID)
		if err != nil {
			return err
		}
		if !owner {
			return ErrDenied
		}
	}
	return nil
}

func validTarget(unitType unit.Type, mode perm.AccessMode) bool {
	return (mode == perm.AccessModeRead || mode == perm.AccessModeWrite) &&
		slices.Contains([]unit.Type{unit.TypeCode, unit.TypeIssues, unit.TypePullRequests, unit.TypeReleases, unit.TypeProjects}, unitType)
}

func (c *Context) RequireRepository(ctx context.Context, repoID int64, unitType unit.Type, mode perm.AccessMode) (*repo_model.Repository, error) {
	if c == nil || c.doer == nil || !validTarget(unitType, mode) || repoID <= 0 {
		return nil, ErrDenied
	}
	repo, err := repo_model.GetRepositoryByID(ctx, repoID)
	if repo_model.IsErrRepoNotExist(err) {
		return nil, ErrDenied
	} else if err != nil {
		return nil, err
	}
	if repo.OwnerID != c.orgID {
		return nil, ErrDenied
	}
	p, err := access_model.GetDoerRepoPermission(ctx, repo, c.doer)
	if err != nil {
		return nil, err
	}
	if !p.CanAccess(mode, unitType) {
		return nil, ErrDenied
	}
	return repo, nil
}

// QuerySpec is request-local; create it again after a permission change.
type QuerySpec struct {
	orgID   int64
	repoIDs []int64
}

func (s QuerySpec) OrganizationID() int64 {
	return s.orgID
}

func (s QuerySpec) RepositoryIDs() []int64 {
	return slices.Clone(s.repoIDs)
}

func (s QuerySpec) ToConds() builder.Cond {
	if s.orgID <= 0 || len(s.repoIDs) == 0 {
		return builder.Expr("1 = 0")
	}
	return builder.Eq{"org_id": s.orgID}.And(builder.In("repo_id", s.repoIDs))
}

func (c *Context) Query(ctx context.Context, unitType unit.Type) (QuerySpec, error) {
	if c == nil || c.doer == nil || !validTarget(unitType, perm.AccessModeRead) {
		return QuerySpec{}, ErrDenied
	}
	var repos []*repo_model.Repository
	if err := db.GetEngine(ctx).Where("owner_id = ?", c.orgID).Asc("id").Find(&repos); err != nil {
		return QuerySpec{}, err
	}
	spec := QuerySpec{orgID: c.orgID}
	for _, repo := range repos {
		p, err := access_model.GetDoerRepoPermission(ctx, repo, c.doer)
		if err != nil {
			return QuerySpec{}, err
		}
		if p.CanRead(unitType) {
			spec.repoIDs = append(spec.repoIDs, repo.ID)
		}
	}
	return spec, nil
}
