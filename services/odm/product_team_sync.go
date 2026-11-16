// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	git_model "gitea.dev/models/git"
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

// SyncProductTeam creates or updates the mapped Gitea Team, members, repository access and branch protection.
// The operation is idempotent. Failures are recorded on the product team for later retry.
func SyncProductTeam(ctx context.Context, teamID int64) error {
	err := syncProductTeam(ctx, teamID)
	if err != nil {
		if updateErr := odm_model.UpdateProductTeamSyncState(ctx, teamID, 0, odm_model.ProductTeamSyncStatusError, err.Error()); updateErr != nil {
			log.Error("Update product team %d sync error state failed: %v", teamID, updateErr)
		}
		return err
	}
	return nil
}

func syncProductTeam(ctx context.Context, teamID int64) error {
	team, err := odm_model.GetProductTeamByID(ctx, teamID)
	if err != nil {
		return err
	}

	version, err := odm_model.GetProductVersionByID(ctx, team.ProductVersionID)
	if err != nil {
		return err
	}

	product, err := odm_model.GetProductByID(ctx, version.ProductID)
	if err != nil {
		return err
	}

	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return fmt.Errorf("读取产品仓库失败: %w", err)
	}

	org, err := GetSystemOrg(ctx)
	if err != nil {
		return err
	}

	if repo.OwnerID != org.ID {
		return fmt.Errorf("产品仓库 %s 尚未归属系统默认组织，请先迁移仓库", repo.FullName())
	}

	giteaTeam, err := ensureProductGiteaTeam(ctx, org.ID, team)
	if err != nil {
		return err
	}

	if err := repo_service.TeamAddRepository(ctx, giteaTeam, repo); err != nil {
		return fmt.Errorf("关联产品仓库到 Gitea Team 失败: %w", err)
	}

	if err := syncProductGiteaTeamMembers(ctx, giteaTeam, team.ID); err != nil {
		return err
	}

	if err := syncProductBranchProtection(ctx, repo, version.BranchName, giteaTeam.ID); err != nil {
		return err
	}

	if err := odm_model.UpdateProductTeamSyncState(ctx, team.ID, giteaTeam.ID, odm_model.ProductTeamSyncStatusSynced, ""); err != nil {
		return err
	}
	return nil
}

func ensureProductGiteaTeam(ctx context.Context, orgID int64, team *odm_model.ProductTeam) (*organization.Team, error) {
	if team.GiteaTeamID > 0 {
		giteaTeam, err := organization.GetTeamByID(ctx, team.GiteaTeamID)
		if err == nil && giteaTeam.OrgID == orgID {
			return giteaTeam, nil
		}
		if err != nil && !organization.IsErrTeamNotExist(err) {
			return nil, fmt.Errorf("读取已映射的 Gitea Team 失败: %w", err)
		}
		log.Warn("Mapped Gitea Team %d for product team %d is missing, recreating", team.GiteaTeamID, team.ID)
	}

	name := fmt.Sprintf("odm-pt-%d", team.ID)
	existing, err := organization.GetTeam(ctx, orgID, name)
	if err == nil {
		return existing, nil
	}
	if !organization.IsErrTeamNotExist(err) {
		return nil, fmt.Errorf("查询 Gitea Team 失败: %w", err)
	}

	giteaTeam := &organization.Team{
		OrgID:                   orgID,
		Name:                    name,
		Description:             fmt.Sprintf("ODM product team %d", team.ID),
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

func syncProductGiteaTeamMembers(ctx context.Context, giteaTeam *organization.Team, productTeamID int64) error {
	wanted, err := odm_model.ListProductTeamMembers(ctx, productTeamID)
	if err != nil {
		return err
	}

	wantedIDs := make(map[int64]struct{}, len(wanted))
	for _, member := range wanted {
		wantedIDs[member.UserID] = struct{}{}
		user, err := user_model.GetUserByID(ctx, member.UserID)
		if err != nil {
			return fmt.Errorf("读取产品团队成员 %d 失败: %w", member.UserID, err)
		}
		if err := org_service.AddTeamMember(ctx, giteaTeam, user); err != nil {
			return fmt.Errorf("同步成员 %s 到 Gitea Team 失败: %w", user.Name, err)
		}
	}

	current, err := organization.GetTeamMembers(ctx, &organization.SearchMembersOptions{TeamID: giteaTeam.ID})
	if err != nil {
		return fmt.Errorf("读取 Gitea Team 成员失败: %w", err)
	}

	for _, user := range current {
		if _, ok := wantedIDs[user.ID]; ok {
			continue
		}
		if err := org_service.RemoveTeamMember(ctx, giteaTeam, user); err != nil {
			return fmt.Errorf("从 Gitea Team 移除成员 %s 失败: %w", user.Name, err)
		}
	}
	return nil
}

func syncProductBranchProtection(ctx context.Context, repo *repo_model.Repository, branchName string, giteaTeamID int64) error {
	if branchName == "" {
		return fmt.Errorf("产品版本未记录分支名称")
	}

	rule, err := git_model.GetProtectedBranchRuleByName(ctx, repo.ID, branchName)
	if err != nil {
		return fmt.Errorf("读取分支保护规则失败: %w", err)
	}
	if rule == nil {
		rule = &git_model.ProtectedBranch{
			RepoID:   repo.ID,
			RuleName: branchName,
		}
	}

	rule.CanPush = true
	rule.EnableWhitelist = true
	rule.CanForcePush = false

	opts := git_model.WhitelistOptions{
		TeamIDs:          []int64{giteaTeamID},
		ForcePushUserIDs: rule.ForcePushAllowlistUserIDs,
		ForcePushTeamIDs: rule.ForcePushAllowlistTeamIDs,
		DeletionUserIDs:  rule.DeletionAllowlistUserIDs,
		DeletionTeamIDs:  rule.DeletionAllowlistTeamIDs,
		MergeUserIDs:     rule.MergeWhitelistUserIDs,
		MergeTeamIDs:     rule.MergeWhitelistTeamIDs,
		ApprovalsUserIDs: rule.ApprovalsWhitelistUserIDs,
		ApprovalsTeamIDs: rule.ApprovalsWhitelistTeamIDs,
		BypassUserIDs:    rule.BypassAllowlistUserIDs,
		BypassTeamIDs:    rule.BypassAllowlistTeamIDs,
	}

	if err := git_model.UpdateProtectBranch(ctx, repo, rule, opts); err != nil {
		return fmt.Errorf("更新分支保护白名单失败: %w", err)
	}
	return nil
}

// SyncAllProductTeams synchronizes every product team to Gitea.
func SyncAllProductTeams(ctx context.Context, logger log.Logger, autofix bool) error {
	teams, err := odm_model.ListProductTeams(ctx)
	if err != nil {
		return err
	}

	if len(teams) == 0 {
		logger.Info("No product teams to synchronize")
		return nil
	}

	var unsynced int
	for _, team := range teams {
		if team.SyncStatus != odm_model.ProductTeamSyncStatusSynced || team.GiteaTeamID == 0 {
			unsynced++
			logger.Warn("product team %d (version %d) sync_status=%s gitea_team_id=%d error=%s", team.ID, team.ProductVersionID, team.SyncStatus, team.GiteaTeamID, team.LastSyncError)
		}
	}

	if unsynced == 0 {
		logger.Info("All %d product teams are synchronized", len(teams))
		if !autofix {
			return nil
		}
	} else {
		logger.Warn("Found %d of %d product teams that are not synchronized", unsynced, len(teams))
	}

	if !autofix {
		logger.Info("Run `gitea doctor check --run odm-sync-product-teams --fix` to synchronize these teams")
		return nil
	}

	var failed int
	for _, team := range teams {
		if err := SyncProductTeam(ctx, team.ID); err != nil {
			failed++
			logger.Error("Failed to sync product team %d: %v", team.ID, err)
			continue
		}
		logger.Info("Synchronized product team %d", team.ID)
	}
	if failed > 0 {
		return fmt.Errorf("failed to sync %d of %d product teams", failed, len(teams))
	}
	return nil
}
