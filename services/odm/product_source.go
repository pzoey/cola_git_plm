package odm

import (
	"context"
	"encoding/json"
	"fmt"

	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	git_module "gitea.dev/modules/git"
	"gitea.dev/services/repository"
)

type ProductReleaseSource struct {
	Product    *odm_model.Product
	Version    *odm_model.ProductVersion
	Release    *odm_model.ProductRelease
	Repository *repo_model.Repository
	BOM        []*odm_model.BOM
}

// GetProductReleaseSource validates and loads a released product version.
func GetProductReleaseSource(
	ctx context.Context,
	productID int64,
	releaseID int64,
) (*ProductReleaseSource, error) {
	if productID <= 0 || releaseID <= 0 {
		return nil, fmt.Errorf("来源产品或正式发布记录无效")
	}

	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return nil, err
	}

	release := new(odm_model.ProductRelease)
	has, err := db.GetEngine(ctx).
		Where("id = ? AND release_status = ?",
			releaseID,
			odm_model.ProductReleaseReleased,
		).
		Get(release)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("只能选择已经正式发布的产品版本")
	}

	version := new(odm_model.ProductVersion)
	has, err = db.GetEngine(ctx).
		Where(
			"id = ? AND product_id = ?",
			release.ProductVersionID,
			productID,
		).
		Get(version)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("正式发布记录与来源产品不匹配")
	}

	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return nil, err
	}

	gitRepo, err := git_module.OpenRepository(ctx, repo)
	if err != nil {
		return nil, err
	}
	defer gitRepo.Close()

	if !gitRepo.IsTagExist(ctx, release.GitTag) {
		return nil, fmt.Errorf("来源正式发布 Tag 不存在")
	}

	tag, err := gitRepo.GetTag(ctx, release.GitTag)
	if err != nil {
		return nil, err
	}

	if tag.Type != "tag" || tag.Object.String() != release.CommitSHA {
		return nil, fmt.Errorf("来源正式发布 Tag 与 Commit SHA 不一致")
	}

	if _, err := gitRepo.GetCommit(release.CommitSHA); err != nil {
		return nil, fmt.Errorf("来源发布 Commit 不存在: %w", err)
	}

	var bom []*odm_model.BOM
	if err := json.Unmarshal(
		[]byte(release.BOMSnapshot),
		&bom,
	); err != nil {
		return nil, fmt.Errorf("解析正式发布 BOM 快照失败: %w", err)
	}

	return &ProductReleaseSource{
		Product:    product,
		Version:    version,
		Release:    release,
		Repository: repo,
		BOM:        bom,
	}, nil
}

// copyReleasedBOM copies an immutable release BOM snapshot to a new version.
func copyReleasedBOM(
	ctx context.Context,
	source []*odm_model.BOM,
	targetVersionID int64,
) error {
	if targetVersionID <= 0 {
		return fmt.Errorf("目标产品版本无效")
	}

	items := make([]*odm_model.BOM, 0, len(source))

	for _, line := range source {
		if line == nil || line.MaterialID <= 0 {
			return fmt.Errorf("来源 BOM 包含无效物料")
		}

		items = append(items, &odm_model.BOM{
			ProductVersionID: targetVersionID,
			MaterialID:       line.MaterialID,
			Quantity:         line.Quantity,
			Unit:             line.Unit,
			Remark:           line.Remark,
		})
	}

	if len(items) == 0 {
		return nil
	}

	if _, err := db.GetEngine(ctx).Insert(&items); err != nil {
		return fmt.Errorf("复制正式 BOM 失败: %w", err)
	}

	return nil
}

// ensureSourceHasNoActiveRelease checks that the selected source version
// is not currently being changed by an unfinished release task.
func ensureSourceHasNoActiveRelease(
	ctx context.Context,
	version *odm_model.ProductVersion,
) error {
	if version.ActiveReleaseID > 0 {
		return fmt.Errorf("来源产品版本正在进行发版审批，暂不能升级或派生")
	}

	pending, err := odm_model.ListPendingBOMUpdateRecords(
		ctx,
		version.ID,
	)
	if err != nil {
		return err
	}
	if len(pending) > 0 {
		return fmt.Errorf("来源产品版本存在待提交 BOM 变更")
	}

	return nil
}

// ensureReleaseVersionUnique prevents duplicate version codes.
func ensureReleaseVersionUnique(
	ctx context.Context,
	productID int64,
	versionCode string,
) error {
	exists, err := db.GetEngine(ctx).
		Where(
			"product_id = ? AND LOWER(version_code) = LOWER(?)",
			productID,
			versionCode,
		).
		Exist(new(odm_model.ProductVersion))
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("产品版本编号已经存在")
	}

	return nil
}

// getSourceBranch creates a new development branch from a released commit.
func getSourceBranch(
	ctx context.Context,
	source *ProductReleaseSource,
	doerID int64,
	branchName string,
) (*git_model.Branch, error) {
	gitRepo, err := git_module.OpenRepository(ctx, source.Repository)
	if err != nil {
		return nil, err
	}
	defer gitRepo.Close()

	if err := repository.CreateNewBranchFromCommit(
		ctx,
		nil,
		source.Repository,
		gitRepo,
		source.Release.CommitSHA,
		branchName,
	); err != nil {
		return nil, err
	}

	branch, err := git_model.GetBranchExisting(
		ctx,
		source.Repository.ID,
		branchName,
	)
	if err != nil {
		return nil, err
	}

	return branch, nil
}
