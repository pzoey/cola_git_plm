// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	repo_service "gitea.dev/services/repository"
)

// ProductRepoOwner describes a product repository that is not owned by the system organization.
type ProductRepoOwner struct {
	ProductID   int64
	ProductCode string
	RepoID      int64
	RepoName    string
	OwnerID     int64
	OwnerName   string
}

// ListProductReposOutsideSystemOrg returns product repositories whose owner is not the default organization.
func ListProductReposOutsideSystemOrg(ctx context.Context) ([]*ProductRepoOwner, error) {
	org, err := GetSystemOrg(ctx)
	if err != nil {
		return nil, err
	}

	var rows []*ProductRepoOwner
	err = db.GetEngine(ctx).
		Table("odm_product").
		Select("odm_product.id AS product_id, odm_product.product_code, repository.id AS repo_id, repository.name AS repo_name, repository.owner_id, repository.owner_name").
		Join("INNER", "repository", "repository.id = odm_product.repo_id").
		Where("repository.owner_id <> ?", org.ID).
		Asc("odm_product.id").
		Find(&rows)
	if err != nil {
		return nil, fmt.Errorf("查询未归属系统组织的产品仓库失败：%w", err)
	}
	return rows, nil
}

// MigrateProductReposToSystemOrg transfers existing product repositories to the default organization.
// It uses Gitea's native StartRepositoryTransfer so repository IDs, Git history, branches, tags
// and ODM product associations are preserved. Already migrated repositories are skipped.
// When autofix is false, the function only reports repositories that still need migration.
func MigrateProductReposToSystemOrg(ctx context.Context, logger log.Logger, autofix bool) error {
	if _, err := EnsureSystemOrg(ctx); err != nil {
		return err
	}

	rows, err := ListProductReposOutsideSystemOrg(ctx)
	if err != nil {
		return err
	}

	if len(rows) == 0 {
		logger.Info("All product repositories already belong to the system organization")
		return nil
	}

	org, err := GetSystemOrg(ctx)
	if err != nil {
		return err
	}

	logger.Warn("Found %d product repository(ies) not owned by the system organization %s", len(rows), org.Name)
	for _, row := range rows {
		logger.Warn("product %s (id=%d) repository %s/%s (repo id=%d)", row.ProductCode, row.ProductID, row.OwnerName, row.RepoName, row.RepoID)
	}

	if !autofix {
		logger.Info("Run `gitea doctor check --run odm-migrate-product-repos --fix` to transfer these repositories")
		return nil
	}

	admin, err := user_model.GetAdminUser(ctx)
	if err != nil {
		return fmt.Errorf("无法获取管理员帐号，产品仓库迁移需要管理员执行 Gitea 原生仓库转移：%w", err)
	}

	var failed int
	for _, row := range rows {
		if err := transferProductRepo(ctx, admin, org.AsUser(), row); err != nil {
			failed++
			logger.Error("Failed to transfer product %s repository %s/%s (repo id=%d): %v", row.ProductCode, row.OwnerName, row.RepoName, row.RepoID, err)
			continue
		}
		logger.Info("Transferred product %s repository %s/%s (repo id=%d) to %s", row.ProductCode, row.OwnerName, row.RepoName, row.RepoID, org.Name)
	}

	if failed > 0 {
		return fmt.Errorf("有 %d / %d 个产品仓库迁移失败，失败原因已在上方逐条报告。已成功迁入系统组织的仓库不会被重复处理", failed, len(rows))
	}
	return nil
}

func transferProductRepo(ctx context.Context, doer, newOwner *user_model.User, row *ProductRepoOwner) error {
	repo, err := repo_model.GetRepositoryByID(ctx, row.RepoID)
	if err != nil {
		return fmt.Errorf("读取仓库失败：%w", err)
	}
	if err := repo.LoadOwner(ctx); err != nil {
		return fmt.Errorf("读取仓库所有者失败：%w", err)
	}
	if repo.OwnerID == newOwner.ID {
		return nil
	}

	if repo.Status == repo_model.RepositoryPendingTransfer {
		if err := completePendingSystemOrgTransfer(ctx, doer, newOwner, repo, row); err != nil {
			return err
		}
		return nil
	}

	// Use the native transfer service so the repository ID and Git history stay unchanged.
	// Do not update repository.owner_id directly.
	if err := repo_service.StartRepositoryTransfer(ctx, doer, newOwner, repo, nil); err != nil {
		return describeTransferError(newOwner, row, err)
	}

	// A non-direct transfer leaves a pending record; finish it in the same run.
	fresh, reloadErr := repo_model.GetRepositoryByID(ctx, repo.ID)
	if reloadErr != nil {
		return fmt.Errorf("仓库转移已发起，但无法重新读取仓库 %s/%s（repo id=%d）的状态：%w", row.OwnerName, row.RepoName, row.RepoID, reloadErr)
	}
	if fresh.Status == repo_model.RepositoryPendingTransfer {
		if err := completePendingSystemOrgTransfer(ctx, doer, newOwner, fresh, row); err != nil {
			return err
		}
	}

	return nil
}

func completePendingSystemOrgTransfer(ctx context.Context, doer, newOwner *user_model.User, repo *repo_model.Repository, row *ProductRepoOwner) error {
	pending, err := repo_model.GetPendingRepositoryTransfer(ctx, repo)
	if err != nil {
		return fmt.Errorf("仓库 %s/%s（repo id=%d）处于待迁移状态，但无法读取迁移记录：%w", row.OwnerName, row.RepoName, row.RepoID, err)
	}
	if err := pending.LoadAttributes(ctx); err != nil {
		return fmt.Errorf("读取仓库 %s/%s（repo id=%d）的待迁移记录失败：%w", row.OwnerName, row.RepoName, row.RepoID, err)
	}
	if pending.Recipient == nil || pending.Recipient.ID != newOwner.ID {
		recipient := "未知目标"
		if pending.Recipient != nil {
			recipient = pending.Recipient.Name
		}
		return fmt.Errorf("仓库 %s/%s（repo id=%d）已有进行中的所有权迁移，目标为 %s，不是系统组织 %s。请先处理该迁移后再执行本命令", row.OwnerName, row.RepoName, row.RepoID, recipient, newOwner.Name)
	}
	if err := repo_service.AcceptTransferOwnership(ctx, repo, doer); err != nil {
		return fmt.Errorf("接受仓库 %s/%s（repo id=%d）迁入系统组织失败：%w", row.OwnerName, row.RepoName, row.RepoID, err)
	}
	return nil
}

func describeTransferError(newOwner *user_model.User, row *ProductRepoOwner, err error) error {
	if repo_model.IsErrRepoAlreadyExist(err) {
		return fmt.Errorf("无法将仓库 %s/%s（repo id=%d）迁入系统组织 %s：该组织下已有同名仓库。仓库 ID 和产品关联保持不变，请先处理名称冲突后再迁移：%w", row.OwnerName, row.RepoName, row.RepoID, newOwner.Name, err)
	}
	if repo_model.IsErrRepoTransferInProgress(err) {
		return fmt.Errorf("仓库 %s/%s（repo id=%d）已有进行中的所有权迁移，本次未重复发起：%w", row.OwnerName, row.RepoName, row.RepoID, err)
	}
	if repo_service.IsRepositoryLimitReached(err) {
		return fmt.Errorf("无法将仓库 %s/%s（repo id=%d）迁入系统组织 %s：目标组织已达到仓库数量上限：%w", row.OwnerName, row.RepoName, row.RepoID, newOwner.Name, err)
	}
	return fmt.Errorf("使用 Gitea 原生仓库转移将 %s/%s（repo id=%d）迁入系统组织 %s 失败：%w", row.OwnerName, row.RepoName, row.RepoID, newOwner.Name, err)
}
