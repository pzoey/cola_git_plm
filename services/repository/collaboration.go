// Copyright 2016 The Gogs Authors. All rights reserved.
// Copyright 2020 The Gitea Authors.
// SPDX-License-Identifier: MIT

package repository

import (
	"context"
	"fmt"

	audit_model "gitea.dev/models/audit"
	"gitea.dev/models/db"
	issues_model "gitea.dev/models/issues"
	"gitea.dev/models/perm"
	access_model "gitea.dev/models/perm/access"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	"gitea.dev/services/audit"

	"xorm.io/builder"
)

func AddOrUpdateCollaborator(ctx context.Context, repo *repo_model.Repository, u *user_model.User, mode perm.AccessMode) error {
	if mode < perm.AccessModeRead || mode > perm.AccessModeAdmin {
		return perm.ErrInvalidAccessMode
	}
	return updateCollaboratorGrant(ctx, repo, u, mode, false, false, perm.AccessModeNone)
}

// SetProjectCollaborator adds, changes or revokes only the grant from the
// opportunity. A separate direct grant managed in Gitea is left intact.
func SetProjectCollaborator(ctx context.Context, repo *repo_model.Repository, u *user_model.User, mode perm.AccessMode) error {
	if mode < perm.AccessModeNone || mode > perm.AccessModeAdmin {
		return perm.ErrInvalidAccessMode
	}
	return updateCollaboratorGrant(ctx, repo, u, mode, true, false, perm.AccessModeNone)
}

// DeleteCollaboration clears the grant supplied directly by a Gitea admin.
func DeleteCollaboration(ctx context.Context, repo *repo_model.Repository, collaborator *user_model.User) error {
	return updateCollaboratorGrant(ctx, repo, collaborator, perm.AccessModeNone, false, false, perm.AccessModeNone)
}

// RevokeCollaboration clears both grant sources for moderation actions.
func RevokeCollaboration(ctx context.Context, repo *repo_model.Repository, collaborator *user_model.User) error {
	return updateCollaboratorGrant(ctx, repo, collaborator, perm.AccessModeNone, false, true, perm.AccessModeNone)
}

func deleteCollaborationByMode(ctx context.Context, repo *repo_model.Repository, collaborator *user_model.User, mode perm.AccessMode) error {
	return updateCollaboratorGrant(ctx, repo, collaborator, perm.AccessModeNone, false, false, mode)
}

func updateCollaboratorGrant(ctx context.Context, repo *repo_model.Repository, u *user_model.User, mode perm.AccessMode, project, revokeAll bool, onlyMode perm.AccessMode) error {
	if err := repo.LoadOwner(ctx); err != nil {
		return err
	}
	if mode != perm.AccessModeNone &&
		(user_model.IsUserBlockedBy(ctx, u, repo.OwnerID) || user_model.IsUserBlockedBy(ctx, repo.Owner, u.ID)) {
		return user_model.ErrBlockedUser
	}

	var before, after perm.AccessMode
	if err := db.WithTx(ctx, func(ctx context.Context) error {
		where := builder.Eq{"repo_id": repo.ID, "user_id": u.ID}
		// Serialize updates to the two grants when the row already exists.
		// A simultaneous first insert is rejected by the native unique index.
		if _, err := db.GetEngine(ctx).Where(where).NoAutoTime().SetExpr("id", "id").Update(new(repo_model.Collaboration)); err != nil {
			return err
		}
		c, has, err := db.Get[repo_model.Collaboration](ctx, where)
		if err != nil {
			return err
		}
		if onlyMode != perm.AccessModeNone && (!has || c.Mode != onlyMode) {
			return nil
		}
		if !has {
			if mode == perm.AccessModeNone {
				return nil
			}
			c = &repo_model.Collaboration{RepoID: repo.ID, UserID: u.ID}
		}

		oldMode, oldProjectMode := c.Mode, c.ProjectMode
		before = c.EffectiveMode()
		switch {
		case revokeAll:
			c.Mode, c.ProjectMode = perm.AccessModeNone, perm.AccessModeNone
		case project:
			c.ProjectMode = mode
		default:
			c.Mode = mode
		}
		after = c.EffectiveMode()
		switch {
		case !has:
			// Include mode explicitly: a project-only row must not fall back
			// to the database's native default (direct Write).
			if _, err := db.GetEngine(ctx).Cols("repo_id", "user_id", "mode", "project_mode", "created_unix", "updated_unix").Insert(c); err != nil {
				return err
			}
		case after == perm.AccessModeNone:
			if _, err := db.GetEngine(ctx).ID(c.ID).Delete(new(repo_model.Collaboration)); err != nil {
				return err
			}
		case oldMode != c.Mode || oldProjectMode != c.ProjectMode:
			if _, err := db.GetEngine(ctx).ID(c.ID).Cols("mode", "project_mode").Update(c); err != nil {
				return err
			}
		}

		if err := access_model.RecalculateUserAccess(ctx, repo, u); err != nil {
			return err
		}
		if after >= before {
			return nil
		}
		if err = ReconsiderWatches(ctx, repo, u); err != nil {
			return err
		}
		return ReconsiderRepoIssuesAssignee(ctx, repo, u)
	}); err != nil {
		return err
	}

	switch {
	case before == after:
	case before == perm.AccessModeNone:
		audit.Record(ctx, audit_model.RepositoryCollaboratorAdd, repo, "collaborator", u.Name, "access_mode", after.ToString())
	case after == perm.AccessModeNone:
		audit.Record(ctx, audit_model.RepositoryCollaboratorRemove, repo, "collaborator", u.Name)
	default:
		audit.Record(ctx, audit_model.RepositoryCollaboratorAccess, repo, "collaborator", u.Name, "access_mode", after.ToString())
	}
	return nil
}

func ReconsiderRepoIssuesAssignee(ctx context.Context, repo *repo_model.Repository, user *user_model.User) error {
	if canAssigned, err := access_model.CanBeAssigned(ctx, user, repo); err != nil || canAssigned {
		return err
	}

	if _, err := db.GetEngine(ctx).Where(builder.Eq{"assignee_id": user.ID}).
		In("issue_id", builder.Select("id").From("issue").Where(builder.Eq{"repo_id": repo.ID})).
		Delete(&issues_model.IssueAssignees{}); err != nil {
		return fmt.Errorf("Could not delete assignee[%d] %w", user.ID, err)
	}
	return nil
}

func ReconsiderWatches(ctx context.Context, repo *repo_model.Repository, user *user_model.User) error {
	permission, err := access_model.GetIndividualUserRepoPermission(ctx, repo, user)
	if err != nil || permission.HasAnyUnitAccessOrPublicAccess() {
		return err
	}
	if err := repo_model.WatchRepoAuto(ctx, user, repo, false); err != nil {
		return err
	}

	// Remove all stopwatches a user has running in the repository
	if err := issues_model.RemoveStopwatchesByRepoID(ctx, user.ID, repo.ID); err != nil {
		return err
	}

	// Remove all IssueWatches a user has subscribed to in the repository
	return issues_model.RemoveIssueWatchersByRepoID(ctx, user.ID, repo.ID)
}
