// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	odm_model "gitea.dev/models/odm"
	access_model "gitea.dev/models/perm/access"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unit"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/git"
	"gitea.dev/modules/git/gitcmd"
	"gitea.dev/modules/globallock"
	"gitea.dev/modules/log"
	repo_module "gitea.dev/modules/repository"
	repo_service "gitea.dev/services/repository"
)

const (
	ProductDevelopmentPermission = "odm:product:start-development"
	SchemeConfirmPermission      = "odm:product:confirm-scheme"
	SchemeDevelopmentPermission  = "odm:product:start-scheme-development"
)

func lockProductEngineering(ctx context.Context, productID int64) (globallock.ReleaseFunc, error) {
	return globallock.Lock(ctx, fmt.Sprintf("odm-product-engineering-%d", productID))
}

func requireEngineeringAction(ctx context.Context, doer *user_model.User, productID int64, permission string) error {
	ok, err := UserHasPerm(ctx, doer, permission)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("没有执行此操作的权限")
	}
	return EnsureUserCanWriteProduct(ctx, doer, productID)
}

// StartProductDevelopment creates or resumes the product's private repository.
// The initial Git ref is not yet a scheme's branch binding.
func StartProductDevelopment(ctx context.Context, doer *user_model.User, productID int64) error {
	if err := requireEngineeringAction(ctx, doer, productID, ProductDevelopmentPermission); err != nil {
		return err
	}
	unlock, err := lockProductEngineering(ctx, productID)
	if err != nil {
		return err
	}
	defer unlock()

	product, err := GetProduct(ctx, doer, productID)
	if err != nil {
		return err
	}
	if product.HasRepository() {
		repo, err := loadEngineeringRepository(ctx, product.RepoID)
		if err != nil {
			return err
		}
		if product.ProductStatus != odm_model.ProductStatusDevelopment {
			return fmt.Errorf("当前产品状态不能开始开发")
		}
		if err := verifyEngineeringDefaultBranch(ctx, repo); err != nil {
			return err
		}
		return SyncProductGitAccess(ctx, product.ID)
	}
	if product.ProductStatus != odm_model.ProductStatusPlanning {
		return fmt.Errorf("只有规划中的产品可以开始开发")
	}

	repo, err := reserveProductRepository(ctx, doer, product)
	if err != nil {
		log.Warn("ODM product %d cannot provision its repository: %v", product.ID, err)
		return err
	}
	if err := verifyEngineeringDefaultBranch(ctx, repo); err != nil {
		return err
	}
	if repo.Status == repo_model.RepositoryBeingMigrated {
		// The server may have stopped after the initial branch and its database
		// record were created, but before the native ready flag was installed.
		if err := repo_service.CheckDaemonExportOK(ctx, repo); err != nil {
			return fmt.Errorf("恢复工程仓库配置失败: %w", err)
		}
		if _, _, err := gitcmd.NewCommand("update-server-info").WithRepo(repo).RunStdString(ctx); err != nil {
			return fmt.Errorf("恢复工程仓库信息失败: %w", err)
		}
	}
	if err := HardenProductRepositoryAccess(ctx, repo); err != nil {
		return err
	}

	err = db.WithTx(ctx, func(tx context.Context) error {
		if err := requireEngineeringAction(tx, doer, product.ID, ProductDevelopmentPermission); err != nil {
			return err
		}
		updated, err := db.GetEngine(tx).ID(product.ID).
			Where("product_status = ? AND repo_id IS NULL AND pending_repo_id = ?", odm_model.ProductStatusPlanning, repo.ID).
			Cols("repo_id", "pending_repo_id", "product_status").
			Update(&odm_model.Product{RepoID: repo.ID, ProductStatus: odm_model.ProductStatusDevelopment})
		if err != nil {
			return err
		}
		if updated != 1 {
			return fmt.Errorf("产品已被其他操作更新，请刷新再试")
		}
		if repo.Status != repo_model.RepositoryReady {
			repo.Status = repo_model.RepositoryReady
			if err := repo_model.UpdateRepositoryColsWithAutoTime(tx, repo, "status"); err != nil {
				return err
			}
		}
		// On failure the binding rolls back, leaving the same reservation for retry.
		return SyncProductGitAccess(tx, product.ID)
	})
	if err != nil {
		log.Warn("ODM product %d cannot finalize reserved repository %d: %v", product.ID, repo.ID, err)
		return fmt.Errorf("未能完成工程仓库绑定，可重试: %w", err)
	}
	log.Info("ODM product %d entered development with repository %d by user %d", product.ID, repo.ID, doer.ID)
	return nil
}

func reserveProductRepository(ctx context.Context, doer *user_model.User, product *odm_model.Product) (*repo_model.Repository, error) {
	org, err := GetSystemOrg(ctx)
	if err != nil {
		return nil, err
	}
	name := strings.ToLower(product.ProductCode)
	if product.PendingRepoID > 0 {
		pending := product.PendingRepoID
		repo, err := repo_model.GetRepositoryByID(ctx, pending)
		switch {
		case err == nil:
			if repo.OwnerID != org.ID || repo.LowerName != name || !repo.IsPrivate || repo.IsArchived ||
				(repo.Status != repo_model.RepositoryReady && repo.Status != repo_model.RepositoryBeingMigrated) {
				return nil, fmt.Errorf("保留的工程仓库归属或状态已变化，请联系管理员核对")
			}
			exists, err := git.IsRepositoryExist(ctx, repo)
			if err != nil {
				return nil, err
			}
			if exists {
				return repo, nil
			}
			if repo.Status != repo_model.RepositoryBeingMigrated {
				return nil, fmt.Errorf("保留的工程仓库文件缺失，请联系管理员核对")
			}
			// The DB row belongs to this operation and no Git directory exists.
			if err := repo_service.DeleteRepositoryDirectly(ctx, repo.ID); err != nil && !repo_model.IsErrRepoNotExist(err) {
				return nil, fmt.Errorf("清理未初始化的工程仓库失败: %w", err)
			}
		case !repo_model.IsErrRepoNotExist(err):
			return nil, err
		}
		n, err := db.GetEngine(ctx).ID(product.ID).
			Where("repo_id IS NULL AND product_status = ? AND pending_repo_id = ?", odm_model.ProductStatusPlanning, pending).
			Cols("pending_repo_id").Update(&odm_model.Product{})
		if err != nil {
			return nil, err
		}
		if n != 1 {
			return nil, fmt.Errorf("产品已被其他操作更新，请刷新再试")
		}
	}

	// Refuse an unreserved Git directory, even if there is no matching DB row.
	if exists, err := git.IsRepositoryExist(ctx, &repo_model.Repository{OwnerName: org.Name, Name: name}); err != nil {
		return nil, err
	} else if exists {
		return nil, fmt.Errorf("已有同名工程仓库，不会自动绑定，请联系管理员核对")
	}
	repo, err := repo_service.CreateRepositoryDirectly(ctx, doer, org.AsUser(), repo_service.CreateRepoOptions{
		Name:                    name,
		Description:             product.Description,
		IsPrivate:               true,
		AutoInit:                true,
		SkipCreatorCollaborator: true,
		Readme:                  "Default",
		Status:                  repo_model.RepositoryBeingMigrated,
		ReserveInTransaction: func(tx context.Context, repo *repo_model.Repository) error {
			n, err := db.GetEngine(tx).ID(product.ID).
				Where("repo_id IS NULL AND product_status = ? AND pending_repo_id = 0", odm_model.ProductStatusPlanning).
				Cols("pending_repo_id").Update(&odm_model.Product{PendingRepoID: repo.ID})
			if err != nil {
				return err
			}
			if n != 1 {
				return fmt.Errorf("产品已被其他操作更新，请刷新再试")
			}
			return nil
		},
	}, true)
	if repo_model.IsErrRepoAlreadyExist(err) || repo_model.IsErrRepoFilesAlreadyExist(err) {
		return nil, fmt.Errorf("已有同名工程仓库，不会自动绑定，请联系管理员核对")
	}
	if err != nil {
		return nil, fmt.Errorf("建立工程仓库失败，产品仍在规划中: %w", err)
	}
	return repo, nil
}

func loadEngineeringRepository(ctx context.Context, repoID int64) (*repo_model.Repository, error) {
	repo, err := repo_model.GetRepositoryByID(ctx, repoID)
	if err != nil {
		return nil, err
	}
	org, err := GetSystemOrg(ctx)
	if err != nil {
		return nil, err
	}
	if repo.OwnerID != org.ID || !repo.IsPrivate || repo.IsArchived || repo.Status != repo_model.RepositoryReady {
		return nil, fmt.Errorf("该产品没有可用的私有工程仓库")
	}
	return repo, nil
}

func verifyEngineeringDefaultBranch(ctx context.Context, repo *repo_model.Repository) error {
	g, closer, err := OpenProductEngineeringRepository(ctx, repo)
	if err != nil {
		return fmt.Errorf("工程仓库尚未初始化完成，请联系管理员核对")
	}
	defer closer.Close()
	branch, err := git_model.GetBranchExisting(ctx, repo.ID, repo.DefaultBranch)
	if err != nil {
		return fmt.Errorf("工程仓库尚未生成默认分支记录，请联系管理员核对: %w", err)
	}
	sha, err := g.GetBranchCommitID(ctx, repo.DefaultBranch)
	if err != nil || branch.ID <= 0 || !strings.EqualFold(sha, branch.CommitID) {
		return fmt.Errorf("默认分支未初始化完成或记录不一致，请联系管理员核对")
	}
	return nil
}

func loadEngineeringScheme(ctx context.Context, doer *user_model.User, productID, schemeID int64, permission string) (*odm_model.ProductVersion, error) {
	if err := requireEngineeringAction(ctx, doer, productID, permission); err != nil {
		return nil, err
	}
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, schemeID); err != nil {
		return nil, err
	}
	return odm_model.GetProductVersionByID(ctx, schemeID)
}

// ConfirmProductScheme records a business decision only; neither Git resource
// needs to exist when the scheme is confirmed.
func ConfirmProductScheme(ctx context.Context, doer *user_model.User, productID, schemeID int64) error {
	unlock, err := lockProductEngineering(ctx, productID)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := loadEngineeringScheme(ctx, doer, productID, schemeID, SchemeConfirmPermission); err != nil {
		return err
	}
	err = odm_model.WithProductVersionCoordination(ctx, schemeID, func(tx context.Context, scheme *odm_model.ProductVersion) error {
		if scheme.ProductID == productID && isUnboundScheme(scheme) && scheme.VersionStatus == odm_model.ProductVersionStatusConfirmed {
			return nil
		}
		if scheme.ProductID != productID || !CanEditPlanningBOM(scheme) {
			return fmt.Errorf("只有未绑定分支的草稿或沟通中的方案可以确认")
		}
		before, err := schemeState(tx, scheme)
		if err != nil {
			return err
		}
		scheme.VersionStatus = odm_model.ProductVersionStatusConfirmed
		n, err := db.GetEngine(tx).ID(schemeID).Cols("version_status").Update(scheme)
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("方案已被其他操作更新，请刷新再试")
		}
		return recordSchemeSnapshot(tx, scheme, doer.ID, "confirm", "确认方案并锁定前期 BOM", before)
	})
	if err != nil {
		return err
	}
	log.Info("ODM product %d scheme %d was confirmed by user %d", productID, schemeID, doer.ID)
	return nil
}

// ProductHasEngineeringScheme determines whether a source must be chosen. This
// boolean intentionally does not reveal engineering schemes outside the user's scope.
func ProductHasEngineeringScheme(ctx context.Context, productID int64) (bool, error) {
	return db.GetEngine(ctx).Where("product_id = ? AND branch_id > 0", productID).
		Exist(new(odm_model.ProductVersion))
}

// StartSchemeDevelopment links the first engineering scheme to the default
// branch, or creates a distinct branch at a user-selected scheme's exact commit.
func StartSchemeDevelopment(ctx context.Context, doer *user_model.User, productID, schemeID, sourceID int64) error {
	unlock, err := lockProductEngineering(ctx, productID)
	if err != nil {
		return err
	}
	defer unlock()
	scheme, err := loadEngineeringScheme(ctx, doer, productID, schemeID, SchemeDevelopmentPermission)
	if err != nil {
		return err
	}
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return err
	}
	if product.ProductStatus != odm_model.ProductStatusDevelopment || !product.HasRepository() {
		return fmt.Errorf("请先让产品开始开发并建立工程仓库")
	}
	repo, err := loadEngineeringRepository(ctx, product.RepoID)
	if err != nil {
		return err
	}
	permission, err := access_model.GetIndividualUserRepoPermission(ctx, repo, doer)
	if err != nil {
		return err
	}
	if !permission.CanWrite(unit.TypeCode) {
		return fmt.Errorf("没有仓库写入权限；如刚加入机会点，请等仓库权限同步后重试")
	}
	g, closer, err := OpenProductEngineeringRepository(ctx, repo)
	if err != nil {
		return fmt.Errorf("无法打开产品工程仓库: %w", err)
	}
	defer closer.Close()
	if scheme.HasBranch() {
		if scheme.VersionStatus != odm_model.ProductVersionStatusDevelopment {
			return fmt.Errorf("该方案当前状态不能开始开发")
		}
		branch, err := git_model.GetBranchExisting(ctx, repo.ID, scheme.BranchName)
		if err != nil || branch.ID != scheme.BranchID {
			return fmt.Errorf("已有分支绑定失效，请联系管理员核对")
		}
		_, err = g.GetBranchCommitID(ctx, branch.Name)
		return err
	}
	if scheme.VersionStatus != odm_model.ProductVersionStatusConfirmed {
		return fmt.Errorf("请先确认方案")
	}

	alreadyBound, err := ProductHasEngineeringScheme(ctx, productID)
	if err != nil {
		return err
	}
	branchName := repo.DefaultBranch
	if scheme.PendingBranchBaseSHA != "" || alreadyBound || sourceID > 0 || scheme.SourceCommitSHA != "" {
		branchName = fmt.Sprintf("odm-scheme/%d", schemeID)
		if err := prepareSchemeBranch(ctx, doer, repo, g, scheme, branchName, sourceID); err != nil {
			log.Warn("ODM product %d scheme %d cannot prepare its branch: %v", productID, schemeID, err)
			return err
		}
	}
	if err := applyEmptyPushBranchProtection(ctx, repo, branchName); err != nil {
		return err
	}
	sha, err := g.GetBranchCommitID(ctx, branchName)
	if err != nil || (scheme.PendingBranchBaseSHA != "" && !strings.EqualFold(scheme.PendingBranchBaseSHA, sha)) {
		return fmt.Errorf("工程分支不存在或提交与已选基线不一致，方案仍待开发")
	}
	branch, err := git_model.GetBranchExisting(ctx, repo.ID, branchName)
	if git_model.IsErrBranchNotExist(err) {
		// A completed Git write may have outlived its post-receive DB update.
		if _, _, err := repo_module.SyncRepoBranchesWithRepo(ctx, repo, g, doer.ID); err != nil {
			return fmt.Errorf("同步工程分支记录失败，可重试: %w", err)
		}
		branch, err = git_model.GetBranchExisting(ctx, repo.ID, branchName)
	}
	if err != nil {
		return err
	}
	if branch.ID <= 0 || !strings.EqualFold(sha, branch.CommitID) {
		return fmt.Errorf("工程分支记录尚未同步，请稍后重试")
	}
	if err := bindEngineeringBranch(ctx, doer, product, scheme, branch); err != nil {
		log.Warn("ODM product %d scheme %d cannot bind branch %d: %v", productID, schemeID, branch.ID, err)
		return fmt.Errorf("未能完成工程分支绑定，可重试: %w", err)
	}
	log.Info("ODM product %d scheme %d entered development on branch %d by user %d", productID, schemeID, branch.ID, doer.ID)
	return nil
}

func prepareSchemeBranch(ctx context.Context, doer *user_model.User, repo *repo_model.Repository, g *git.Repository, scheme *odm_model.ProductVersion, name string, sourceID int64) error {
	if scheme.PendingBranchBaseSHA != "" {
		if sourceID != 0 && sourceID != scheme.PendingBranchSourceID {
			return fmt.Errorf("该方案已有待完成的分支，重试时不能更改来源")
		}
		sourceID = scheme.PendingBranchSourceID
	}
	// An upgrade draft already has a validated, user-selected baseline. Keep
	// it paired with the BOM snapshot rather than silently using a newer head.
	if scheme.PendingBranchBaseSHA == "" && scheme.SourceCommitSHA != "" && scheme.SourceVersionID > 0 {
		if sourceID != 0 && sourceID != scheme.SourceVersionID {
			return fmt.Errorf("该方案的工程基线已在建档时确定")
		}
		sourceID = scheme.SourceVersionID
	}
	if sourceID <= 0 || sourceID == scheme.ID {
		return fmt.Errorf("请选择本产品下已进入工程阶段的来源方案")
	}
	if scheme.SourceReleaseID > 0 {
		if err := EnsureCanReadData(ctx, doer, "product_release", scheme.SourceReleaseID); err != nil {
			return err
		}
	}
	if err := EnsureUserCanWriteProductVersion(ctx, doer, scheme.ProductID, sourceID); err != nil {
		return fmt.Errorf("没有访问来源方案的权限: %w", err)
	}
	source, err := odm_model.GetProductVersionByID(ctx, sourceID)
	if err != nil {
		return err
	}
	if !source.HasBranch() {
		return fmt.Errorf("来源方案尚未绑定工程分支")
	}
	sourceBranch, err := git_model.GetBranchExisting(ctx, repo.ID, source.BranchName)
	if err != nil || sourceBranch.ID != source.BranchID {
		return fmt.Errorf("来源方案的工程分支已失效")
	}

	existing, refErr := g.GetBranchCommitID(ctx, name)
	if refErr != nil && !git.IsErrNotExist(refErr) {
		return refErr
	}
	if scheme.PendingBranchBaseSHA == "" {
		previous, err := git_model.GetBranches(ctx, repo.ID, []string{name}, true)
		if err != nil {
			return err
		}
		if refErr == nil || len(previous) != 0 {
			return fmt.Errorf("发现未由当前方案保留的同名工程分支，不会自动接管")
		}
		sourceSHA := scheme.SourceCommitSHA
		if sourceSHA == "" {
			sourceSHA, err = g.GetBranchCommitID(ctx, sourceBranch.Name)
			if err != nil {
				return fmt.Errorf("无法读取来源方案的工程提交: %w", err)
			}
		}
		if _, err := g.GetCommit(ctx, sourceSHA); err != nil {
			return fmt.Errorf("来源方案的工程提交不可用: %w", err)
		}
		n, err := db.GetEngine(ctx).ID(scheme.ID).
			Where("product_id = ? AND version_status = ? AND branch_id = 0 AND branch_name = ? AND pending_branch_base_sha = ?",
				scheme.ProductID, odm_model.ProductVersionStatusConfirmed, "", "").
			Cols("pending_branch_base_sha", "pending_branch_source_id").
			Update(&odm_model.ProductVersion{PendingBranchBaseSHA: sourceSHA, PendingBranchSourceID: sourceID})
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("方案已被其他操作更新，请刷新再试")
		}
		scheme.PendingBranchBaseSHA, scheme.PendingBranchSourceID = sourceSHA, sourceID
	}

	// Only a branch matching an existing reservation's exact baseline can be
	// resumed. A failed Git write does not change the scheme's lifecycle state.
	if refErr == nil {
		if !strings.EqualFold(existing, scheme.PendingBranchBaseSHA) {
			return fmt.Errorf("同名分支与已保留的工程基线不一致，不会自动接管")
		}
		return nil
	}
	if _, err := g.GetCommit(ctx, scheme.PendingBranchBaseSHA); err != nil {
		return fmt.Errorf("已选工程基线不可用: %w", err)
	}
	if err := applyEmptyPushBranchProtection(ctx, repo, name); err != nil {
		return err
	}
	ctx = repo_module.ContextWithOfficialGitWrite(ctx)
	if err := repo_service.CreateNewBranchFromCommit(ctx, doer, repo, g, scheme.PendingBranchBaseSHA, name); err != nil {
		return fmt.Errorf("建立工程分支失败，方案仍待开发，可重试: %w", err)
	}
	return nil
}

func bindEngineeringBranch(ctx context.Context, doer *user_model.User, product *odm_model.Product, scheme *odm_model.ProductVersion, branch *git_model.Branch) error {
	if branch.RepoID != product.RepoID {
		return fmt.Errorf("工程分支不属于本产品")
	}
	return db.WithTx(ctx, func(tx context.Context) error {
		// Serialize the final binding in the DB as well as at the service
		// boundary, so two first schemes cannot claim the same default branch.
		if _, err := db.GetEngine(tx).ID(product.ID).NoAutoTime().SetExpr("id", "id").Update(new(odm_model.Product)); err != nil {
			return err
		}
		live, err := odm_model.GetProductByID(tx, product.ID)
		if err != nil {
			return err
		}
		if live.RepoID != product.RepoID || live.ProductStatus != odm_model.ProductStatusDevelopment {
			return fmt.Errorf("所属产品的工程状态已变化，请刷新再试")
		}
		if _, err := loadEngineeringScheme(tx, doer, product.ID, scheme.ID, SchemeDevelopmentPermission); err != nil {
			return err
		}
		others := db.GetEngine(tx).Where("product_id = ? AND id <> ?", product.ID, scheme.ID)
		if scheme.PendingBranchBaseSHA == "" {
			others.Where("branch_id > 0")
		} else {
			others.Where("branch_id = ? OR branch_name = ?", branch.ID, branch.Name)
		}
		used, err := others.Exist(new(odm_model.ProductVersion))
		if err != nil {
			return err
		}
		if used {
			return fmt.Errorf("已有方案绑定该分支；后续方案请另选来源")
		}
		change := &odm_model.ProductVersion{
			BranchID: branch.ID, BranchName: branch.Name,
			VersionStatus:   odm_model.ProductVersionStatusDevelopment,
			SourceVersionID: scheme.SourceVersionID, SourceCommitSHA: scheme.SourceCommitSHA,
		}
		if change.SourceVersionID == 0 {
			change.SourceVersionID = scheme.PendingBranchSourceID
		}
		if change.SourceCommitSHA == "" {
			change.SourceCommitSHA = branch.CommitID
		}
		n, err := db.GetEngine(tx).ID(scheme.ID).
			Where("product_id = ? AND version_status = ? AND branch_id = 0 AND branch_name = ? AND pending_branch_base_sha = ? AND pending_branch_source_id = ?",
				product.ID, odm_model.ProductVersionStatusConfirmed, "", scheme.PendingBranchBaseSHA, scheme.PendingBranchSourceID).
			Cols("branch_id", "branch_name", "version_status", "source_version_id", "source_commit_sha", "pending_branch_base_sha", "pending_branch_source_id").
			Update(change)
		if err != nil {
			return err
		}
		if n != 1 {
			return fmt.Errorf("方案已被其他操作更新，请刷新再试")
		}
		return nil
	})
}
