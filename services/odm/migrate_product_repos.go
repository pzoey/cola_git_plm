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
		return nil, fmt.Errorf("list product repositories outside system organization: %w", err)
	}
	return rows, nil
}

// MigrateProductReposToSystemOrg transfers existing product repositories to the default organization.
// Repository IDs, Git history, branches, tags and ODM product associations are preserved.
// When autofix is false, the function only reports repositories that still need migration.
func MigrateProductReposToSystemOrg(ctx context.Context, logger log.Logger, autofix bool) error {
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
		return fmt.Errorf("get admin user for repository transfer: %w", err)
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
		return fmt.Errorf("failed to transfer %d of %d product repositories", failed, len(rows))
	}
	return nil
}

func transferProductRepo(ctx context.Context, doer, newOwner *user_model.User, row *ProductRepoOwner) error {
	repo, err := repo_model.GetRepositoryByID(ctx, row.RepoID)
	if err != nil {
		return err
	}
	if err := repo.LoadOwner(ctx); err != nil {
		return err
	}
	if repo.OwnerID == newOwner.ID {
		return nil
	}

	// Use the native transfer service so the repository ID and Git history stay unchanged.
	return repo_service.StartRepositoryTransfer(ctx, doer, newOwner, repo, nil)
}
