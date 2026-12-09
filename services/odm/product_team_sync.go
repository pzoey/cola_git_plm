// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/organization"
	"gitea.dev/models/perm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/structs"
	org_service "gitea.dev/services/org"
	repo_service "gitea.dev/services/repository"
)

// SyncProductTeamByVersionID synchronizes the product team of a version to a Gitea Team.
func SyncProductTeamByVersionID(ctx context.Context, versionID int64) error {
	team, err := odm_model.GetProductTeamByVersionID(ctx, versionID)
	if err != nil {
		return err
	}
	return SyncProductTeam(ctx, team.ID)
}

// SyncProductTeam reconciles the technical Gitea team with live project
// membership. The historical business-team rows are never read for grants.
func SyncProductTeam(ctx context.Context, teamID int64) error {
	var beforeRevision int64 = -1
	err := db.WithTx(ctx, func(txCtx context.Context) error {
		// A write lock works on SQLite as well as databases with row locks.
		if _, err := db.GetEngine(txCtx).ID(teamID).NoAutoTime().SetExpr("id", "id").Update(new(odm_model.ProductTeam)); err != nil {
			return err
		}
		team, err := odm_model.GetProductTeamByID(txCtx, teamID)
		if err != nil {
			return err
		}
		beforeRevision = team.SyncRevision
		version, product, err := productGitAccessBinding(txCtx, team)
		if err != nil {
			return err
		}
		if !product.HasRepository() || !version.HasBranch() {
			return nil
		}
		targetIDs, err := productGitAccessUsers(txCtx, product, version.ID)
		if err != nil {
			return err
		}
		revision, err := odm_model.SaveProductGitAccessTarget(txCtx, team, targetIDs)
		if err != nil {
			return err
		}
		giteaTeamID, err := syncProductTeamRevision(txCtx, team, version, product, targetIDs)
		if err != nil {
			return err
		}
		return odm_model.MarkProductTeamSyncSucceeded(txCtx, teamID, revision, giteaTeamID)
	})
	if err != nil && beforeRevision >= 0 {
		if updateErr := odm_model.MarkProductTeamSyncFailed(ctx, teamID, beforeRevision, err.Error()); updateErr != nil {
			log.Error("Update product Git mapping %d sync state failed: %v", teamID, updateErr)
		}
	}
	return err
}

func productGitAccessBinding(ctx context.Context, team *odm_model.ProductTeam) (*odm_model.ProductVersion, *odm_model.Product, error) {
	version, err := odm_model.GetProductVersionByID(ctx, team.ProductVersionID)
	if err != nil {
		return nil, nil, err
	}
	product, err := odm_model.GetProductByID(ctx, version.ProductID)
	return version, product, err
}

func productGitAccessUsers(ctx context.Context, product *odm_model.Product, versionID int64) ([]int64, error) {
	ids, err := odm_model.ListProductProjectAccessUserIDs(ctx, product)
	if err != nil || len(ids) == 0 {
		return ids, err
	}
	users, err := user_model.GetUsersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	ids = ids[:0]
	for _, user := range users {
		if !user.IsActive || user.ProhibitLogin || user.Type != user_model.UserTypeIndividual {
			continue
		}
		canRead, err := CanReadProductVersionData(ctx, user, versionID)
		if err != nil {
			return nil, err
		}
		if canRead {
			ids = append(ids, user.ID)
		}
	}
	return ids, nil
}

func syncProductTeamRevision(ctx context.Context, team *odm_model.ProductTeam, version *odm_model.ProductVersion, product *odm_model.Product, targetIDs []int64) (int64, error) {
	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return 0, fmt.Errorf("读取产品仓库失败: %w", err)
	}
	org, err := GetSystemOrg(ctx)
	if err != nil {
		return 0, err
	}
	if repo.OwnerID != org.ID {
		return 0, fmt.Errorf("产品仓库 %s 尚未归属系统默认组织，请先迁移仓库", repo.FullName())
	}
	giteaTeam, err := ensureProductGiteaTeam(ctx, org.ID, team)
	if err != nil {
		return 0, err
	}
	if err := repo_service.TeamAddRepository(ctx, giteaTeam, repo); err != nil {
		return 0, fmt.Errorf("关联产品仓库到 Gitea Team 失败: %w", err)
	}
	if err := syncProductGiteaTeamMembers(ctx, giteaTeam, targetIDs); err != nil {
		return 0, err
	}
	if err := HardenProductRepositoryAccess(ctx, repo, giteaTeam.ID); err != nil {
		return 0, err
	}
	if err := syncProductBranchProtection(ctx, repo, version.BranchName); err != nil {
		return 0, err
	}
	return giteaTeam.ID, nil
}

func ensureProductGiteaTeam(ctx context.Context, orgID int64, team *odm_model.ProductTeam) (*organization.Team, error) {
	name := fmt.Sprintf("odm-pt-%d", team.ID)
	if team.GiteaTeamID > 0 {
		giteaTeam, err := organization.GetTeamByID(ctx, team.GiteaTeamID)
		if err == nil && giteaTeam.OrgID == orgID && giteaTeam.Name == name && !giteaTeam.IncludesAllRepositories && giteaTeam.AccessMode == perm.AccessModeWrite && !giteaTeam.CanCreateOrgRepo {
			return giteaTeam, nil
		}
		if err != nil && !organization.IsErrTeamNotExist(err) {
			return nil, fmt.Errorf("读取已映射的 Gitea Team 失败: %w", err)
		}
		log.Warn("Mapped Gitea Team %d for product team %d is missing, recreating", team.GiteaTeamID, team.ID)
	}

	existing, err := organization.GetTeam(ctx, orgID, name)
	if err == nil {
		if existing.IncludesAllRepositories || existing.AccessMode != perm.AccessModeWrite || existing.CanCreateOrgRepo {
			return nil, fmt.Errorf("拒绝使用超出范围的 Gitea Team 作为产品 Git 权限映射")
		}
		return existing, nil
	}
	if !organization.IsErrTeamNotExist(err) {
		return nil, fmt.Errorf("查询 Gitea Team 失败: %w", err)
	}

	giteaTeam := &organization.Team{
		OrgID:                   orgID,
		Name:                    name,
		Description:             fmt.Sprintf("ColaFlow Git access mapping %d", team.ID),
		AccessMode:              perm.AccessModeWrite,
		IncludesAllRepositories: false,
		CanCreateOrgRepo:        false,
		Visibility:              structs.VisibleTypePrivate,
	}
	if err := org_service.NewTeam(ctx, giteaTeam); err != nil {
		return nil, fmt.Errorf("创建 Gitea Team 失败: %w", err)
	}
	return giteaTeam, nil
}

func syncProductGiteaTeamMembers(ctx context.Context, giteaTeam *organization.Team, targetIDs []int64) error {
	wantedIDs := make(map[int64]struct{}, len(targetIDs))
	for _, userID := range targetIDs {
		wantedIDs[userID] = struct{}{}
	}
	current, err := organization.GetTeamMembers(ctx, &organization.SearchMembersOptions{TeamID: giteaTeam.ID})
	if err != nil {
		return fmt.Errorf("读取 Gitea Team 成员失败: %w", err)
	}
	currentIDs := make(map[int64]struct{}, len(current))
	for _, user := range current {
		currentIDs[user.ID] = struct{}{}
	}

	// Add only missing users, making retries idempotent even if the previous
	// attempt completed some membership writes before an interruption.
	for _, userID := range targetIDs {
		if _, exists := currentIDs[userID]; exists {
			continue
		}
		user, err := user_model.GetUserByID(ctx, userID)
		if err != nil {
			return fmt.Errorf("读取工程权限目标成员 %d 失败: %w", userID, err)
		}
		if err := org_service.AddTeamMember(ctx, giteaTeam, user); err != nil {
			return fmt.Errorf("同步成员 %s 到 Gitea Team 失败: %w", user.Name, err)
		}
	}
	for _, user := range current {
		if _, ok := wantedIDs[user.ID]; ok {
			continue
		}
		if err := org_service.RemoveTeamMember(ctx, giteaTeam, user); err != nil {
			return fmt.Errorf("从 Gitea Team 撤销成员 %s 权限失败: %w", user.Name, err)
		}
	}
	return nil
}

func syncProductBranchProtection(ctx context.Context, repo *repo_model.Repository, branchName string) error {
	if branchName == "" {
		return fmt.Errorf("产品版本未记录分支名称")
	}
	// Version branches stay protected, but the version team is no longer on the
	// push whitelist. Official writes come from the ODM workspace path.
	return applyEmptyPushBranchProtection(ctx, repo, branchName)
}

// SyncAllProductTeams is the existing doctor entry point. It now repairs
// technical grants only, without changing independent historical member rows.
func SyncAllProductTeams(ctx context.Context, logger log.Logger, autofix bool) error {
	teams, err := odm_model.ListProductTeams(ctx)
	if err != nil {
		return err
	}
	var failed int
	for _, team := range teams {
		if err := ctx.Err(); err != nil {
			return err
		}
		check := GetProductTeamSyncCheck(ctx, team)
		if check.InSync && team.SyncStatus == odm_model.ProductTeamSyncStatusSynced && team.SyncedRevision == team.SyncRevision {
			continue
		}
		logger.Warn("Product Git mapping %d (scheme %d) needs sync: missing=%d extra=%d check=%s",
			team.ID, team.ProductVersionID, len(check.MissingMemberIDs), len(check.ExtraMemberIDs), check.CheckError)
		if autofix {
			if err := SyncProductTeam(ctx, team.ID); err != nil {
				failed++
				logger.Error("Failed to reconcile product Git mapping %d: %v", team.ID, err)
			}
		}
	}
	if failed > 0 {
		return fmt.Errorf("failed to reconcile %d product Git mappings", failed)
	}
	return nil
}

// SyncOpportunityProductGitAccess kicks reconciliation after a project team or
// owner change. The periodic retry covers errors, approval and server restarts.
func SyncOpportunityProductGitAccess(ctx context.Context, projectID int64) {
	if projectID <= 0 {
		return
	}
	var ids []int64
	if err := db.GetEngine(ctx).Table("odm_product").In("id", odm_model.ProductIDsForOpportunity(projectID)).Cols("id").Find(&ids); err != nil {
		log.Error("List project %d products for Git access sync: %v", projectID, err)
		return
	}
	for _, id := range ids {
		syncProductGitAccessAfterChange(ctx, id)
	}
}

func syncProductGitAccessAfterChange(ctx context.Context, productID int64) {
	if productID <= 0 {
		return
	}
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		log.Error("Load product %d for Git access sync: %v", productID, err)
		return
	}
	if !product.HasRepository() {
		return
	}
	versions, err := odm_model.ListProductVersions(ctx, productID)
	if err != nil {
		log.Error("List product %d schemes for Git access sync: %v", productID, err)
		return
	}
	for _, version := range versions {
		if version.HasBranch() {
			if err := SyncProductTeamByVersionID(ctx, version.ID); err != nil {
				log.Error("Sync product %d scheme %d Git access: %v", productID, version.ID, err)
			}
		}
	}
}
