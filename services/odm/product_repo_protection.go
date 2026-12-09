// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	git_model "gitea.dev/models/git"
	repo_model "gitea.dev/models/repo"
)

const (
	productProtectedTagPattern = "*"
	productProtectedBranchRule = "*"
)

// HardenProductRepositoryAccess protects Git writes without changing repository
// grants. Official writes still go through ODM workspace and release paths.
func HardenProductRepositoryAccess(ctx context.Context, repo *repo_model.Repository) error {
	if repo == nil || repo.ID <= 0 {
		return fmt.Errorf("产品仓库无效")
	}
	if err := syncProductTagProtection(ctx, repo); err != nil {
		return err
	}
	return syncProductCatchAllBranchProtection(ctx, repo)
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
	if len(rule.AllowlistUserIDs) == 0 && len(rule.AllowlistTeamIDs) == 0 {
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
	if rule != nil && rule.CanPush && rule.EnableWhitelist && !rule.CanForcePush &&
		len(rule.WhitelistUserIDs) == 0 && len(rule.WhitelistTeamIDs) == 0 &&
		len(rule.ForcePushAllowlistUserIDs) == 0 && len(rule.ForcePushAllowlistTeamIDs) == 0 &&
		len(rule.BypassAllowlistUserIDs) == 0 && len(rule.BypassAllowlistTeamIDs) == 0 {
		return nil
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
