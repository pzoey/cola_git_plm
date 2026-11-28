// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	git_model "gitea.dev/models/git"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/organization"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	repo_service "gitea.dev/services/repository"
)

const (
	productProtectedTagPattern = "*"
	productProtectedBranchRule = "*"
)

// HardenProductRepositoryAccess removes leftover write grants from a product
// repository and installs catch-all branch and tag protection. Version team
// members keep read and repository-level write through the mapped Gitea Team,
// but they are not on the push whitelist; official ODM writes go through the
// workspace and release paths.
func HardenProductRepositoryAccess(ctx context.Context, repo *repo_model.Repository, extraAllowedTeamIDs ...int64) error {
	if repo == nil || repo.ID <= 0 {
		return fmt.Errorf("产品仓库无效")
	}
	if err := removeProductRepoCollaborators(ctx, repo); err != nil {
		return err
	}
	if err := removeUnwantedProductRepoTeams(ctx, repo, extraAllowedTeamIDs...); err != nil {
		return err
	}
	if err := syncProductTagProtection(ctx, repo); err != nil {
		return err
	}
	if err := syncProductCatchAllBranchProtection(ctx, repo); err != nil {
		return err
	}
	return nil
}

func removeProductRepoCollaborators(ctx context.Context, repo *repo_model.Repository) error {
	collaborators, _, err := repo_model.GetCollaborators(ctx, &repo_model.FindCollaborationOptions{RepoID: repo.ID})
	if err != nil {
		return fmt.Errorf("读取产品仓库协作者失败: %w", err)
	}
	for _, collaborator := range collaborators {
		if collaborator == nil || collaborator.Collaboration == nil || collaborator.Collaboration.UserID <= 0 {
			continue
		}
		user := collaborator.User
		if user == nil || user.ID != collaborator.Collaboration.UserID {
			user = &user_model.User{ID: collaborator.Collaboration.UserID}
		}
		if err := repo_service.DeleteCollaboration(ctx, repo, user); err != nil {
			return fmt.Errorf("移除产品仓库协作者 %d 失败: %w", collaborator.Collaboration.UserID, err)
		}
	}
	return nil
}

func removeUnwantedProductRepoTeams(ctx context.Context, repo *repo_model.Repository, extraAllowedTeamIDs ...int64) error {
	if repo.OwnerID <= 0 {
		return nil
	}
	teams, err := organization.GetRepoTeams(ctx, repo.OwnerID, repo.ID)
	if err != nil {
		return fmt.Errorf("读取产品仓库团队失败: %w", err)
	}
	allowed := make(map[int64]struct{})
	for _, id := range extraAllowedTeamIDs {
		if id > 0 {
			allowed[id] = struct{}{}
		}
	}
	product, err := odm_model.GetProductByRepoID(ctx, repo.ID)
	if err != nil {
		return err
	}
	if product != nil {
		ids, err := odm_model.ListProductGiteaTeamIDsByProductID(ctx, product.ID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if id > 0 {
				allowed[id] = struct{}{}
			}
		}
	}
	for _, team := range teams {
		if team == nil {
			continue
		}
		if _, ok := allowed[team.ID]; ok {
			continue
		}
		if err := repo_service.RemoveRepositoryFromTeam(ctx, team, repo.ID); err != nil {
			return fmt.Errorf("从产品仓库移出团队 %s 失败: %w", team.Name, err)
		}
	}
	return nil
}

func syncProductTagProtection(ctx context.Context, repo *repo_model.Repository) error {
	rule, err := git_model.GetProtectedTagByNamePattern(ctx, repo.ID, productProtectedTagPattern)
	if err != nil {
		return fmt.Errorf("读取产品仓库 Tag 保护失败: %w", err)
	}
	if rule == nil {
		if err := git_model.InsertProtectedTag(ctx, &git_model.ProtectedTag{
			RepoID:           repo.ID,
			NamePattern:      productProtectedTagPattern,
			AllowlistUserIDs: []int64{},
			AllowlistTeamIDs: []int64{},
		}); err != nil {
			return fmt.Errorf("设置产品仓库 Tag 保护失败: %w", err)
		}
		return nil
	}
	rule.AllowlistUserIDs = []int64{}
	rule.AllowlistTeamIDs = []int64{}
	if err := git_model.UpdateProtectedTag(ctx, rule); err != nil {
		return fmt.Errorf("更新产品仓库 Tag 保护失败: %w", err)
	}
	return nil
}

func syncProductCatchAllBranchProtection(ctx context.Context, repo *repo_model.Repository) error {
	return applyEmptyPushBranchProtection(ctx, repo, productProtectedBranchRule)
}

func applyEmptyPushBranchProtection(ctx context.Context, repo *repo_model.Repository, ruleName string) error {
	if ruleName == "" {
		return fmt.Errorf("分支保护规则名称不能为空")
	}
	rule, err := git_model.GetProtectedBranchRuleByName(ctx, repo.ID, ruleName)
	if err != nil {
		return fmt.Errorf("读取分支保护规则失败: %w", err)
	}
	if rule == nil {
		rule = &git_model.ProtectedBranch{
			RepoID:   repo.ID,
			RuleName: ruleName,
		}
	}
	rule.CanPush = true
	rule.EnableWhitelist = true
	rule.CanForcePush = false
	opts := git_model.WhitelistOptions{
		UserIDs:          []int64{},
		TeamIDs:          []int64{},
		ForcePushUserIDs: []int64{},
		ForcePushTeamIDs: []int64{},
		DeletionUserIDs:  rule.DeletionAllowlistUserIDs,
		DeletionTeamIDs:  rule.DeletionAllowlistTeamIDs,
		MergeUserIDs:     rule.MergeWhitelistUserIDs,
		MergeTeamIDs:     rule.MergeWhitelistTeamIDs,
		ApprovalsUserIDs: rule.ApprovalsWhitelistUserIDs,
		ApprovalsTeamIDs: rule.ApprovalsWhitelistTeamIDs,
		BypassUserIDs:    []int64{},
		BypassTeamIDs:    []int64{},
	}
	if err := git_model.UpdateProtectBranch(ctx, repo, rule, opts); err != nil {
		return fmt.Errorf("更新分支保护白名单失败: %w", err)
	}
	return nil
}
