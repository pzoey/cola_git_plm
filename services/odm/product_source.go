package odm

import (
	"context"
	"encoding/json"
	"fmt"

	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	git_module "gitea.dev/modules/git"
	"gitea.dev/services/repository"
)

// ReleasedProductSource contains the verified source of a released product.
type ReleasedProductSource struct {
	Product    *odm_model.Product
	Version    *odm_model.ProductVersion
	Release    *odm_model.ProductRelease
	Repository *repo_model.Repository
	BOM        []*odm_model.BOM
}

// GetProductReleaseSource loads and validates a published release.
func GetProductReleaseSource(
	ctx context.Context,
	productID int64,
	releaseID int64,
) (*ReleasedProductSource, error) {
	if productID <= 0 || releaseID <= 0 {
		return nil, fmt.Errorf("来源产品或正式发布记录无效")
	}

	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return nil, err
	}

	release := new(odm_model.ProductRelease)
	has, err := db.GetEngine(ctx).
		Where(
			"id = ? AND release_status = ?",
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
		return nil, fmt.Errorf("打开来源工程仓库失败: %w", err)
	}
	defer gitRepo.Close()

	if !gitRepo.IsTagExist(ctx, release.GitTag) {
		return nil, fmt.Errorf("来源正式发布 Tag 不存在")
	}

	tag, err := gitRepo.GetTag(ctx, release.GitTag)
	if err != nil {
		return nil, err
	}

	if tag.Type != "tag" ||
		tag.Object.String() != release.CommitSHA {
		return nil, fmt.Errorf("来源正式发布 Tag 与 Commit SHA 不一致")
	}

	if _, err := gitRepo.GetCommit(ctx, release.CommitSHA); err != nil {
		return nil, fmt.Errorf(
			"来源发布 Commit 不存在: %w",
			err,
		)
	}

	var bom []*odm_model.BOM

	if err := json.Unmarshal(
		[]byte(release.BOMSnapshot),
		&bom,
	); err != nil {
		return nil, fmt.Errorf(
			"解析正式发布 BOM 快照失败: %w",
			err,
		)
	}

	return &ReleasedProductSource{
		Product:    product,
		Version:    version,
		Release:    release,
		Repository: repo,
		BOM:        bom,
	}, nil
}

// CopyReleasedBOM copies an immutable release BOM snapshot.
func CopyReleasedBOM(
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

// EnsureSourceHasNoActiveRelease checks source version state.
func EnsureSourceHasNoActiveRelease(
	ctx context.Context,
	version *odm_model.ProductVersion,
) error {
	if version == nil || version.ID <= 0 {
		return fmt.Errorf("来源产品版本无效")
	}

	if version.ActiveReleaseID > 0 {
		return fmt.Errorf("来源产品版本正在进行发版审批")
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

// EnsureReleaseVersionUnique checks version code uniqueness.
func EnsureReleaseVersionUnique(
	ctx context.Context,
	productID int64,
	versionCode string,
) error {
	if productID <= 0 || versionCode == "" {
		return fmt.Errorf("产品或版本编号无效")
	}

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

// CreateBranchFromRelease creates a development branch from a released commit.
func CreateBranchFromRelease(
	ctx context.Context,
	doer *user_model.User,
	source *ReleasedProductSource,
	repo *repo_model.Repository,
	branchName string,
) (*git_model.Branch, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("创建人无效")
	}

	if source == nil || source.Release == nil {
		return nil, fmt.Errorf("来源正式发布记录无效")
	}

	if repo == nil || repo.ID <= 0 {
		return nil, fmt.Errorf("目标工程仓库无效")
	}

	if branchName == "" {
		return nil, fmt.Errorf("研发分支名称不能为空")
	}

	gitRepo, err := git_module.OpenRepository(ctx, repo)
	if err != nil {
		return nil, err
	}
	defer gitRepo.Close()

	if err := repository.CreateNewBranchFromCommit(
		ctx,
		doer,
		repo,
		gitRepo,
		source.Release.CommitSHA,
		branchName,
	); err != nil {
		return nil, fmt.Errorf("创建研发分支失败: %w", err)
	}

	branch, err := git_model.GetBranchExisting(
		ctx,
		repo.ID,
		branchName,
	)
	if err != nil {
		return nil, fmt.Errorf("读取新研发分支失败: %w", err)
	}

	if branch.CommitID != source.Release.CommitSHA {
		return nil, fmt.Errorf("新研发分支起始 Commit 与正式发布版本不一致")
	}

	return branch, nil
}
