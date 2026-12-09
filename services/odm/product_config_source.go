package odm

import (
	"context"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	access_model "gitea.dev/models/perm/access"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unit"
	user_model "gitea.dev/models/user"
	git_module "gitea.dev/modules/git"
)

const (
	ProductVersionSourceRelease = "release"
	ProductVersionSourceBranch  = "branch"
	ProductVersionSourceSHA     = "sha"
)

// ProductConfigSource is a verified baseline for creating a parallel
// configuration version in the same product repository.
type ProductConfigSource struct {
	Product         *odm_model.Product
	Version         *odm_model.ProductVersion
	Release         *odm_model.ProductRelease
	Repository      *repo_model.Repository
	CommitSHA       string
	BOM             []*odm_model.BOM
	SourceType      string
	SourceReleaseID int64
	SourceVersionID int64
}

// NormalizeProductVersionSourceType accepts the wizard source type.
// An empty value means a formal release, matching the original upgrade path.
func NormalizeProductVersionSourceType(raw string) (string, error) {
	switch strings.TrimSpace(strings.ToLower(raw)) {
	case "", ProductVersionSourceRelease:
		return ProductVersionSourceRelease, nil
	case ProductVersionSourceBranch:
		return ProductVersionSourceBranch, nil
	case ProductVersionSourceSHA:
		return ProductVersionSourceSHA, nil
	default:
		return "", fmt.Errorf("不支持的配置来源类型")
	}
}

// CanUserCreateProductConfig reports whether the user may open the
// upgrade wizard and create a parallel configuration version. The
// rule matches the current upgrade path: product access plus
// repository write, and the repository must not be archived.
func CanUserCreateProductConfig(ctx context.Context, doer *user_model.User, productID int64) (bool, error) {
	if err := EnsureUserCanWriteProduct(ctx, doer, productID); err != nil {
		if err == ErrProductNotExist {
			return false, nil
		}
		return false, err
	}
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil || !product.HasRepository() {
		return false, nil
	}
	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return false, nil
	}
	if repo.IsArchived {
		return false, nil
	}
	permission, err := access_model.GetIndividualUserRepoPermission(ctx, repo, doer)
	if err != nil {
		return false, err
	}
	return permission.CanWrite(unit.TypeCode), nil
}

// ResolveProductConfigSource validates a release, readable config
// branch, or commit SHA and returns the formal BOM to copy.
func ResolveProductConfigSource(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	sourceType string,
	releaseID, sourceVersionID int64,
	commitSHA string,
) (*ProductConfigSource, error) {
	sourceType, err := NormalizeProductVersionSourceType(sourceType)
	if err != nil {
		return nil, err
	}
	switch sourceType {
	case ProductVersionSourceRelease:
		return resolveReleaseConfigSource(ctx, doer, productID, releaseID, sourceVersionID)
	case ProductVersionSourceBranch:
		return resolveBranchConfigSource(ctx, doer, productID, sourceVersionID)
	case ProductVersionSourceSHA:
		return resolveSHAConfigSource(ctx, doer, productID, commitSHA)
	default:
		return nil, fmt.Errorf("不支持的配置来源类型")
	}
}

func resolveReleaseConfigSource(
	ctx context.Context,
	doer *user_model.User,
	productID, releaseID, sourceVersionID int64,
) (*ProductConfigSource, error) {
	if err := EnsureCanReadData(ctx, doer, "product_release", releaseID); err != nil {
		return nil, err
	}
	source, err := GetProductReleaseSource(ctx, productID, releaseID)
	if err != nil {
		return nil, err
	}
	if err := ensureWizardSourcePermission(ctx, doer, source, sourceVersionID); err != nil {
		return nil, err
	}
	return &ProductConfigSource{
		Product:         source.Product,
		Version:         source.Version,
		Release:         source.Release,
		Repository:      source.Repository,
		CommitSHA:       source.Release.CommitSHA,
		BOM:             source.BOM,
		SourceType:      ProductVersionSourceRelease,
		SourceReleaseID: source.Release.ID,
		SourceVersionID: source.Version.ID,
	}, nil
}

func resolveBranchConfigSource(
	ctx context.Context,
	doer *user_model.User,
	productID, sourceVersionID int64,
) (*ProductConfigSource, error) {
	if sourceVersionID <= 0 {
		return nil, fmt.Errorf("请选择来源方案")
	}
	if err := EnsureUserCanReadProductVersion(ctx, doer, sourceVersionID); err != nil {
		return nil, err
	}
	version, err := odm_model.GetProductVersionByID(ctx, sourceVersionID)
	if err != nil {
		return nil, err
	}
	if version.ProductID != productID {
		return nil, fmt.Errorf("来源方案不属于该产品")
	}
	if !version.HasBranch() {
		return nil, fmt.Errorf("来源方案尚未开始开发，请选择其他来源")
	}
	product, repo, err := loadProductRepository(ctx, productID)
	if err != nil {
		return nil, err
	}
	if err := ensureProductRepoWritable(ctx, doer, repo); err != nil {
		return nil, err
	}
	gitRepo, closer, err := OpenProductEngineeringRepository(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("打开来源工程仓库失败: %w", err)
	}
	defer closer.Close()
	head, err := gitRepo.GetBranchCommit(ctx, version.BranchName)
	if err != nil {
		return nil, fmt.Errorf("读取来源配置分支当前提交失败: %w", err)
	}
	bom, err := odm_model.ListBOM(ctx, version.ID)
	if err != nil {
		return nil, err
	}
	return &ProductConfigSource{
		Product:         product,
		Version:         version,
		Repository:      repo,
		CommitSHA:       head.ID.String(),
		BOM:             bom,
		SourceType:      ProductVersionSourceBranch,
		SourceVersionID: version.ID,
	}, nil
}

func resolveSHAConfigSource(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	commitSHA string,
) (*ProductConfigSource, error) {
	commitSHA, err := normalizeCommitSHA(commitSHA)
	if err != nil {
		return nil, err
	}
	product, repo, err := loadProductRepository(ctx, productID)
	if err != nil {
		return nil, err
	}
	if err := ensureProductRepoWritable(ctx, doer, repo); err != nil {
		return nil, err
	}
	gitRepo, closer, err := OpenProductEngineeringRepository(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("打开来源工程仓库失败: %w", err)
	}
	defer closer.Close()
	commit, err := gitRepo.GetCommit(ctx, commitSHA)
	if err != nil {
		return nil, fmt.Errorf("找不到此产品的工程变更记录，请核对编号")
	}
	fullSHA := commit.ID.String()
	release, err := getReleasedProductReleaseByCommit(ctx, repo.ID, fullSHA)
	if err != nil {
		return nil, err
	}
	if release != nil {
		return resolveReleaseConfigSource(ctx, doer, productID, release.ID, 0)
	}
	version, err := findReadableSourceVersionForCommit(ctx, doer, gitRepo, productID, fullSHA)
	if err != nil {
		return nil, err
	}
	bom, err := odm_model.ListBOM(ctx, version.ID)
	if err != nil {
		return nil, err
	}
	return &ProductConfigSource{
		Product:         product,
		Version:         version,
		Repository:      repo,
		CommitSHA:       fullSHA,
		BOM:             bom,
		SourceType:      ProductVersionSourceSHA,
		SourceVersionID: version.ID,
	}, nil
}

func loadProductRepository(ctx context.Context, productID int64) (*odm_model.Product, *repo_model.Repository, error) {
	if productID <= 0 {
		return nil, nil, fmt.Errorf("来源产品无效")
	}
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return nil, nil, err
	}
	if !product.HasRepository() {
		return nil, nil, fmt.Errorf("来源产品尚未开始开发，请选择其他来源")
	}
	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return nil, nil, err
	}
	return product, repo, nil
}

func ensureProductRepoWritable(ctx context.Context, doer *user_model.User, repo *repo_model.Repository) error {
	if doer == nil || doer.ID <= 0 {
		return fmt.Errorf("创建人无效")
	}
	if repo == nil || repo.ID <= 0 {
		return fmt.Errorf("目标工程仓库无效")
	}
	permission, err := access_model.GetIndividualUserRepoPermission(ctx, repo, doer)
	if err != nil {
		return err
	}
	if !permission.CanWrite(unit.TypeCode) {
		return fmt.Errorf("没有为该产品创建方案或派生产品的权限")
	}
	return repo.MustNotBeArchived()
}

func normalizeCommitSHA(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if len(value) < 7 || len(value) > 64 {
		return "", fmt.Errorf("工程变更编号格式不正确")
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return "", fmt.Errorf("工程变更编号格式不正确")
		}
	}
	return value, nil
}

func getReleasedProductReleaseByCommit(ctx context.Context, repoID int64, commitSHA string) (*odm_model.ProductRelease, error) {
	if repoID <= 0 || commitSHA == "" {
		return nil, nil
	}
	item := new(odm_model.ProductRelease)
	has, err := db.GetEngine(ctx).
		Where("repo_id = ? AND release_status = ? AND LOWER(commit_sha) = LOWER(?)", repoID, odm_model.ProductReleaseReleased, commitSHA).
		Desc("released_at").
		Desc("id").
		Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

func findReadableSourceVersionForCommit(
	ctx context.Context,
	doer *user_model.User,
	gitRepo *git_module.Repository,
	productID int64,
	commitSHA string,
) (*odm_model.ProductVersion, error) {
	versions, err := ListReadableProductVersions(ctx, doer, productID)
	if err != nil {
		return nil, err
	}
	contained := make([]*odm_model.ProductVersion, 0)
	heads := make([]*odm_model.ProductVersion, 0)
	for _, version := range versions {
		if !version.HasBranch() {
			continue
		}
		ok, err := git_module.IsCommitInBranch(ctx, gitRepo, commitSHA, version.BranchName)
		if err != nil {
			return nil, fmt.Errorf("检查提交是否属于配置分支 %s 失败: %w", version.BranchName, err)
		}
		if !ok {
			continue
		}
		contained = append(contained, version)
		head, err := gitRepo.GetBranchCommit(ctx, version.BranchName)
		if err != nil {
			return nil, fmt.Errorf("读取配置分支 %s 当前提交失败: %w", version.BranchName, err)
		}
		if strings.EqualFold(head.ID.String(), commitSHA) {
			heads = append(heads, version)
		}
	}
	switch {
	case len(contained) == 0:
		return nil, fmt.Errorf("这条工程变更记录不可用，请选择可查看的来源方案或正式版本")
	case len(contained) == 1:
		return contained[0], nil
	case len(heads) == 1:
		return heads[0], nil
	default:
		return nil, fmt.Errorf("这条工程变更记录对应多个方案，请直接选择来源方案")
	}
}
