// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/perm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/globallock"
	"gitea.dev/modules/log"
	repo_service "gitea.dev/services/repository"
)

// SyncProductGitAccess derives the direct grants once per repo, independent of
// how many schemes or branches the product has.
func SyncProductGitAccess(ctx context.Context, productID int64) error {
	unlock, err := globallock.Lock(ctx, fmt.Sprintf("odm-product-git-access-%d", productID))
	if err != nil {
		return err
	}
	defer unlock()
	return reconcileProductGitAccess(ctx, productID, true)
}

func reconcileProductGitAccess(ctx context.Context, productID int64, apply bool) error {
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return err
	}
	if !product.HasRepository() {
		return nil
	}
	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return err
	}
	org, err := GetSystemOrg(ctx)
	if err != nil {
		return err
	}
	if repo.OwnerID != org.ID || !repo.IsPrivate {
		return fmt.Errorf("产品仓库 %s 不是系统组织的私有仓库", repo.FullName())
	}
	if err := repo.LoadOwner(ctx); err != nil {
		return err
	}

	schemes, err := odm_model.ListProductVersions(ctx, product.ID)
	if err != nil {
		return err
	}
	var branches []*odm_model.ProductVersion
	for _, scheme := range schemes {
		if scheme.HasBranch() {
			branches = append(branches, scheme)
		}
	}
	wanted, err := targetProductCollaborators(ctx, product, repo, branches)
	if err != nil {
		return err
	}
	current, _, err := repo_model.GetCollaborators(ctx, &repo_model.FindCollaborationOptions{RepoID: repo.ID})
	if err != nil {
		return err
	}

	var failures []error
	for _, existing := range current {
		c := existing.Collaboration
		u := wanted[c.UserID]
		if u != nil && c.ProjectMode == perm.AccessModeWrite {
			delete(wanted, c.UserID)
			continue
		}
		if u != nil || c.ProjectMode == perm.AccessModeNone {
			continue
		}
		if !apply {
			failures = append(failures, fmt.Errorf("用户 %d 的机会点授权应撤销", c.UserID))
			continue
		}
		u = existing.User
		if u == nil || u.ID != c.UserID {
			u = &user_model.User{ID: c.UserID}
		}
		if err := repo_service.SetProjectCollaborator(ctx, repo, u, perm.AccessModeNone); err != nil {
			failures = append(failures, fmt.Errorf("撤销用户 %d 的机会点授权: %w", c.UserID, err))
		}
	}
	// Revoke stale grants even if a protection repair fails. Never grant fresh
	// access before the product's write protections are in place.
	if !apply {
		for _, uid := range slices.Sorted(maps.Keys(wanted)) {
			failures = append(failures, fmt.Errorf("用户 %d 缺少机会点写权限", uid))
		}
		return errors.Join(failures...)
	}
	if err := protectProductGitAccess(ctx, repo, branches); err != nil {
		return errors.Join(append(failures, err)...)
	}
	for _, uid := range slices.Sorted(maps.Keys(wanted)) {
		if err := repo_service.SetProjectCollaborator(ctx, repo, wanted[uid], perm.AccessModeWrite); err != nil {
			failures = append(failures, fmt.Errorf("设置用户 %d 的机会点写权限: %w", uid, err))
		}
	}
	return errors.Join(failures...)
}

func protectProductGitAccess(ctx context.Context, repo *repo_model.Repository, branches []*odm_model.ProductVersion) error {
	if err := HardenProductRepositoryAccess(ctx, repo); err != nil {
		return err
	}
	for _, branch := range branches {
		if err := applyEmptyPushBranchProtection(ctx, repo, branch.BranchName); err != nil {
			return err
		}
	}
	return nil
}

func targetProductCollaborators(ctx context.Context, product *odm_model.Product, repo *repo_model.Repository, branches []*odm_model.ProductVersion) (map[int64]*user_model.User, error) {
	wanted := make(map[int64]*user_model.User)
	ids, err := odm_model.ListProductProjectAccessUserIDs(ctx, product)
	if err != nil || len(ids) == 0 {
		return wanted, err
	}
	users, err := user_model.GetUsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, user := range users {
		if !user.IsActive || user.ProhibitLogin || user.IsAdmin || user.Type != user_model.UserTypeIndividual ||
			user_model.IsUserBlockedBy(ctx, user, repo.OwnerID) || user_model.IsUserBlockedBy(ctx, repo.Owner, user.ID) {
			continue
		}
		canRead, err := CanReadProductData(ctx, user, product.ID)
		if err != nil {
			return nil, err
		}
		if !canRead {
			continue
		}
		// Keep the earlier engineering data scope: if branches are already
		// linked, the user must also be allowed to see an engineering scheme.
		canRead = len(branches) == 0
		for _, branch := range branches {
			canRead, err = CanReadProductVersionData(ctx, user, branch.ID)
			if err != nil {
				return nil, err
			}
			if canRead {
				break
			}
		}
		if canRead {
			// The opportunity owner and members both retain the existing Git
			// Write level; neither gains native repo settings management.
			wanted[user.ID] = user
		}
	}
	return wanted, nil
}

// ReconcileAllProductGitAccess provides startup/periodic repair and a doctor
// check which can report drift without making changes.
func ReconcileAllProductGitAccess(ctx context.Context, logger log.Logger, autofix bool) error {
	var ids []int64
	if err := db.GetEngine(ctx).Table("odm_product").Where("repo_id > 0").Cols("id").Asc("id").Find(&ids); err != nil {
		return err
	}
	var failures []error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		var err error
		if autofix {
			err = SyncProductGitAccess(ctx, id)
		} else {
			err = reconcileProductGitAccess(ctx, id, false)
		}
		if err != nil {
			logger.Warn("Check engineering Git access for ODM product %d: %v", id, err)
			failures = append(failures, fmt.Errorf("产品 %d: %w", id, err))
		}
	}
	return errors.Join(failures...)
}

func SyncOpportunityProductGitAccess(ctx context.Context, projectID int64) {
	if projectID <= 0 {
		return
	}
	var ids []int64
	if err := db.GetEngine(ctx).Table("odm_product").In("id", odm_model.ProductIDsForOpportunity(projectID)).Cols("id").Find(&ids); err != nil {
		log.Error("List opportunity %d products for Git access sync: %v", projectID, err)
		return
	}
	for _, id := range ids {
		syncProductGitAccessAfterChange(ctx, id)
	}
}

func syncProductGitAccessAfterChange(ctx context.Context, productID int64) {
	if productID > 0 {
		if err := SyncProductGitAccess(ctx, productID); err != nil {
			log.Error("Sync product %d Git access: %v", productID, err)
		}
	}
}
