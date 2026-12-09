package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	git_module "gitea.dev/modules/git"
	repo_module "gitea.dev/modules/repository"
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

	if !product.HasRepository() || release.RepoID != product.RepoID {
		return nil, fmt.Errorf("正式发布记录与来源工程资料不匹配")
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

	if tag.Object.String() != release.CommitSHA {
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
			ProductVersionID:   targetVersionID,
			MaterialID:         line.MaterialID,
			Quantity:           line.Quantity,
			EstimatedUnitPrice: line.EstimatedUnitPrice,
			Unit:               line.Unit,
			Remark:             line.Remark,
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

	pendingCount, err := odm_model.CountPendingBOMUpdateRecords(ctx, version.ID)
	if err != nil {
		return err
	}
	if pendingCount > 0 {
		return fmt.Errorf("来源产品版本存在%d条未提交或正在提交的BOM变更", pendingCount)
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
		return fmt.Errorf("产品或方案编号无效")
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
		return fmt.Errorf("方案编号已经存在")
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
	baselineTag, err := gitRepo.GetTag(ctx, source.Release.GitTag)
	gitRepo.Close()
	if err != nil {
		return nil, fmt.Errorf("读取正式发布基线失败: %w", err)
	}
	if baselineTag.Object.String() != source.Release.CommitSHA {
		return nil, fmt.Errorf("正式发布基线已经变化，请重新选择")
	}

	return createProductBranchFromCommit(ctx, doer, repo, source.Release.CommitSHA, branchName)
}

// createProductBranchFromCommit creates odm/{versionCode} from a verified
// commit using the official ODM Git write path, so the pre-receive hook
// allows the new branch.
func createProductBranchFromCommit(
	ctx context.Context,
	doer *user_model.User,
	repo *repo_model.Repository,
	commitSHA, branchName string,
) (*git_model.Branch, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("创建人无效")
	}
	if repo == nil || repo.ID <= 0 {
		return nil, fmt.Errorf("目标工程仓库无效")
	}
	if branchName == "" {
		return nil, fmt.Errorf("研发分支名称不能为空")
	}
	if commitSHA == "" {
		return nil, fmt.Errorf("来源提交无效")
	}

	ctx = repo_module.ContextWithOfficialGitWrite(ctx)

	gitRepo, err := git_module.OpenRepository(ctx, repo)
	if err != nil {
		return nil, err
	}
	defer gitRepo.Close()

	commit, err := gitRepo.GetCommit(ctx, commitSHA)
	if err != nil {
		return nil, fmt.Errorf("来源提交不存在: %w", err)
	}
	commitSHA = commit.ID.String()

	if err := repository.CreateNewBranchFromCommit(
		ctx,
		doer,
		repo,
		gitRepo,
		commitSHA,
		branchName,
	); err != nil {
		return nil, fmt.Errorf("创建研发版本失败（Repository ID=%d，Branch=%s）: %w", repo.ID, branchName, err)
	}

	branch, err := git_model.GetBranchExisting(
		ctx,
		repo.ID,
		branchName,
	)
	if err != nil {
		return nil, cleanupCreatedProductBranch(ctx, doer, repo, branchName, fmt.Errorf("读取新研发版本失败: %w", err))
	}

	if !strings.EqualFold(branch.CommitID, commitSHA) {
		return nil, cleanupCreatedProductBranch(ctx, doer, repo, branchName, fmt.Errorf("新研发版本起始记录与来源提交不一致"))
	}

	return branch, nil
}

// ensureWizardSourcePermission runs at the service boundary, including for POST requests.
func ensureWizardSourcePermission(ctx context.Context, doer *user_model.User, source *ReleasedProductSource, sourceVersionID int64) error {
	if source == nil || source.Version == nil || source.Repository == nil {
		return fmt.Errorf("来源正式发布记录无效")
	}
	if sourceVersionID < 0 || (sourceVersionID > 0 && source.Version.ID != sourceVersionID) {
		return fmt.Errorf("正式发布记录不属于所选方案")
	}
	return ensureProductRepoWritable(ctx, doer, source.Repository)
}

// cleanupCreatedProductBranch compensates for a failed ODM version transaction.
func cleanupCreatedProductBranch(ctx context.Context, doer *user_model.User, repo *repo_model.Repository, branchName string, cause error) error {
	cleanupCtx := repo_module.ContextWithOfficialGitWrite(context.WithoutCancel(ctx))
	gitRepo, err := git_module.OpenRepository(cleanupCtx, repo)
	if err == nil {
		defer gitRepo.Close()
		err = repository.DeleteBranch(cleanupCtx, doer, repo, gitRepo, branchName)
	}
	if err != nil {
		return fmt.Errorf("%w；清理新研发空间失败（Repository ID=%d，Branch=%s），请联系管理员恢复后重试: %v", cause, repo.ID, branchName, err)
	}
	return cause
}
