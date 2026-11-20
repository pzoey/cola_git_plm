package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	git_module "gitea.dev/modules/git"
)

var releaseTagPattern = regexp.MustCompile(
	`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`,
)

// GetProductReleaseByID returns a release record.
func GetProductReleaseByID(
	ctx context.Context,
	releaseID int64,
) (*odm_model.ProductRelease, error) {
	if releaseID <= 0 {
		return nil, fmt.Errorf("发版记录ID无效")
	}

	item := new(odm_model.ProductRelease)
	has, err := db.GetEngine(ctx).
		ID(releaseID).
		Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("发版记录不存在")
	}

	return item, nil
}

// ListProductReleases returns release records for one version.
func ListProductReleases(
	ctx context.Context,
	versionID int64,
) ([]*odm_model.ProductRelease, error) {
	if versionID <= 0 {
		return nil, fmt.Errorf("产品版本ID无效")
	}

	items := make([]*odm_model.ProductRelease, 0)

	err := db.GetEngine(ctx).
		Where("product_version_id = ?", versionID).
		Desc("created_at").
		Desc("id").
		Find(&items)

	return items, err
}

// CreateProductRelease creates an immutable release candidate.
func CreateProductRelease(
	ctx context.Context,
	productID int64,
	versionID int64,
	tagName string,
	userID int64,
) (*odm_model.ProductRelease, error) {
	tagName = strings.TrimSpace(tagName)

	if productID <= 0 || versionID <= 0 || userID <= 0 {
		return nil, fmt.Errorf("发版参数无效")
	}

	if !releaseTagPattern.MatchString(tagName) ||
		strings.Contains(tagName, "..") ||
		strings.HasSuffix(tagName, ".") {
		return nil, fmt.Errorf("Git Tag 格式不正确")
	}

	version := new(odm_model.ProductVersion)
	has, err := db.GetEngine(ctx).
		Where("id = ? AND product_id = ?", versionID, productID).
		Get(version)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("产品版本不存在")
	}

	allowed, accessErr := odm_model.UserCanReadProductVersion(ctx, userID, versionID)
	if accessErr != nil {
		return nil, accessErr
	}
	if !allowed {
		return nil, fmt.Errorf("没有该产品版本的工程权限")
	}

	if version.ActiveReleaseID > 0 {
		return nil, fmt.Errorf("已有发版任务进行中，当前不能再次创建发版")
	}

	// 检查所有用户的工作区。
	workspaces := make([]*odm_model.CommitWorkspace, 0)

	err = db.GetEngine(ctx).
		Where("product_version_id = ?", versionID).
		In("status",
			ODMWorkspaceStatusOpen,
			ODMWorkspaceStatusCommitting,
			ODMWorkspaceStatusRecoveryRequired,
		).
		Find(&workspaces)
	if err != nil {
		return nil, fmt.Errorf("检查待提交工作区失败: %w", err)
	}

	for _, workspace := range workspaces {
		if workspace.Status != ODMWorkspaceStatusOpen {
			return nil, fmt.Errorf(
				"当前存在正在提交或需要恢复的工程工作区，不能发版",
			)
		}

		changes, err := loadWorkspaceChanges(workspace)
		if err != nil {
			return nil, err
		}

		if len(changes) > 0 {
			return nil, fmt.Errorf(
				"当前存在未提交的工程资料变更，不能创建发版任务",
			)
		}
	}

	// BOM 也必须不存在待提交记录。
	pendingBOM, err := odm_model.ListPendingBOMUpdateRecords(
		ctx,
		versionID,
	)
	if err != nil {
		return nil, err
	}

	if len(pendingBOM) > 0 {
		return nil, fmt.Errorf(
			"当前存在未提交的BOM变更，不能创建发版任务",
		)
	}

	if err := ValidatePendingBOMChanges(ctx, versionID); err != nil {
		return nil, err
	}

	// 读取正式 BOM，生成不可变快照。
	formalBOM, err := odm_model.ListBOM(ctx, versionID)
	if err != nil {
		return nil, err
	}

	snapshot, err := json.Marshal(formalBOM)
	if err != nil {
		return nil, fmt.Errorf("生成BOM快照失败: %w", err)
	}

	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return nil, err
	}

	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return nil, err
	}

	if repo.ID <= 0 {
		return nil, fmt.Errorf("产品工程仓库不存在")
	}

	gitRepo, err := git_module.OpenRepository(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("打开Git仓库失败: %w", err)
	}
	defer gitRepo.Close()

	if gitRepo.IsTagExist(ctx, tagName) {
		return nil, fmt.Errorf("Git Tag 已存在: %s", tagName)
	}

	branch, err := git_model.GetBranchExisting(
		ctx,
		repo.ID,
		version.BranchName,
	)
	if err != nil {
		return nil, err
	}

	if branch.ID != version.BranchID || branch.CommitID == "" {
		return nil, fmt.Errorf("产品版本与Git分支状态不一致")
	}

	release := &odm_model.ProductRelease{
		ProductVersionID: versionID,
		RepoID:           repo.ID,
		ReleaseVersion:   tagName,
		GitTag:           tagName,
		CommitSHA:        branch.CommitID,
		BOMSnapshot:      string(snapshot),
		ReleaseStatus:    odm_model.ProductReleasePendingApproval,
		CreatedBy:        userID,
	}

	// 创建记录和锁定版本必须在同一个数据库事务中。
	err = db.WithTx(ctx, func(txCtx context.Context) error {
		current := new(odm_model.ProductVersion)

		has, err := db.GetEngine(txCtx).
			ID(versionID).
			Get(current)
		if err != nil {
			return err
		}
		if !has || current.ProductID != productID {
			return fmt.Errorf("产品版本不存在")
		}

		if current.ActiveReleaseID != 0 {
			return fmt.Errorf("已有发版任务进行中")
		}

		if _, err := db.GetEngine(txCtx).Insert(release); err != nil {
			return fmt.Errorf("创建发版记录失败: %w", err)
		}

		affected, err := db.GetEngine(txCtx).
			Where("id = ? AND active_release_id = 0", versionID).
			Cols("active_release_id").
			Update(&odm_model.ProductVersion{
				ActiveReleaseID: release.ID,
			})
		if err != nil {
			return err
		}
		if affected == 0 {
			return fmt.Errorf("产品版本已被其他发版任务锁定")
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	return release, nil
}

// ApproveProductRelease creates the final annotated Git tag.
// The operation is idempotent: an existing matching tag can be recovered.
func ApproveProductRelease(
	ctx context.Context,
	releaseID int64,
	approverID int64,
) error {
	if approverID <= 0 {
		return fmt.Errorf("审批人无效")
	}

	release, err := GetProductReleaseByID(ctx, releaseID)
	if err != nil {
		return err
	}

	allowed, accessErr := odm_model.UserCanReadProductVersion(ctx, approverID, release.ProductVersionID)
	if accessErr != nil {
		return accessErr
	}
	if !allowed {
		return fmt.Errorf("没有该产品版本的审批权限")
	}

	if release.ReleaseStatus != odm_model.ProductReleasePendingApproval &&
		release.ReleaseStatus != odm_model.ProductReleaseReleased {
		return fmt.Errorf("当前发版任务不允许审批")
	}

	version := new(odm_model.ProductVersion)
	has, err := db.GetEngine(ctx).
		ID(release.ProductVersionID).
		Get(version)
	if err != nil {
		return err
	}
	if !has {
		return fmt.Errorf("产品版本不存在")
	}

	if release.ReleaseStatus == odm_model.ProductReleaseReleased {
		return nil
	}

	if version.ActiveReleaseID != release.ID {
		return fmt.Errorf("发版任务与产品版本锁定状态不一致")
	}

	repo, err := repo_model.GetRepositoryByID(ctx, release.RepoID)
	if err != nil {
		return err
	}

	gitRepo, err := git_module.OpenRepository(ctx, repo)
	if err != nil {
		return err
	}
	defer gitRepo.Close()

	// Tag 创建失败或数据库保存失败时，允许安全重试。
	if gitRepo.IsTagExist(ctx, release.GitTag) {
		tag, err := gitRepo.GetTag(ctx, release.GitTag)
		if err != nil {
			return err
		}

		if tag.Type != "tag" || tag.Object.String() != release.CommitSHA {
			return fmt.Errorf("已有Git Tag与本次发版Commit不一致")
		}
	} else {
		message := fmt.Sprintf(
			"ODM正式发版\n\n版本：%s\nCommit：%s\nRelease-ID：%d",
			release.ReleaseVersion,
			release.CommitSHA,
			release.ID,
		)

		if err := gitRepo.CreateAnnotatedTag(
			ctx,
			release.GitTag,
			message,
			release.CommitSHA,
		); err != nil {
			return fmt.Errorf("创建Git Tag失败: %w", err)
		}

		tag, err := gitRepo.GetTag(ctx, release.GitTag)
		if err != nil {
			return fmt.Errorf("Git Tag创建后验证失败: %w", err)
		}

		if tag.Type != "tag" || tag.Object.String() != release.CommitSHA {
			return fmt.Errorf("Git Tag目标Commit验证失败")
		}
	}

	// Git Tag 已成功后，再完成数据库状态迁移。
	return db.WithTx(ctx, func(txCtx context.Context) error {
		current := new(odm_model.ProductRelease)

		has, err := db.GetEngine(txCtx).
			ID(releaseID).
			Get(current)
		if err != nil {
			return err
		}
		if !has {
			return fmt.Errorf("发版记录不存在")
		}

		if current.ReleaseStatus == odm_model.ProductReleaseReleased {
			return nil
		}

		if current.ReleaseStatus != odm_model.ProductReleasePendingApproval {
			return fmt.Errorf("发版状态已经发生变化")
		}

		affected, err := db.GetEngine(txCtx).
			Where(
				"id = ? AND release_status = ?",
				releaseID,
				odm_model.ProductReleasePendingApproval,
			).
			Cols("release_status", "released_by", "released_at").
			Update(&odm_model.ProductRelease{
				ReleaseStatus: odm_model.ProductReleaseReleased,
				ReleasedBy:    approverID,
				ReleasedAt:    time.Now(),
			})
		if err != nil {
			return err
		}
		if affected == 0 {
			return fmt.Errorf("发版状态更新失败")
		}

		affected, err = db.GetEngine(txCtx).
			Where(
				"id = ? AND active_release_id = ?",
				current.ProductVersionID,
				releaseID,
			).
			Cols("active_release_id").
			Update(&odm_model.ProductVersion{
				ActiveReleaseID: 0,
			})
		if err != nil {
			return err
		}
		if affected == 0 {
			return fmt.Errorf("发版完成，但产品版本锁定状态更新失败")
		}

		return nil
	})
}

// RejectProductRelease rejects a release and unlocks the version.
// Pending file and BOM changes are deliberately preserved.
func RejectProductRelease(
	ctx context.Context,
	releaseID int64,
	actorID int64,
) error {
	release, err := GetProductReleaseByID(ctx, releaseID)
	if err != nil {
		return err
	}

	allowed, accessErr := odm_model.UserCanReadProductVersion(ctx, actorID, release.ProductVersionID)
	if accessErr != nil { return accessErr }
	if !allowed { return fmt.Errorf("没有该产品版本的审批权限") }

	if release.ReleaseStatus != odm_model.ProductReleasePendingApproval {
		return fmt.Errorf("只有审批中的发版任务可以拒绝")
	}

	return db.WithTx(ctx, func(txCtx context.Context) error {
		affected, err := db.GetEngine(txCtx).
			Where(
				"id = ? AND release_status = ?",
				releaseID,
				odm_model.ProductReleasePendingApproval,
			).
			Cols("release_status").
			Update(&odm_model.ProductRelease{
				ReleaseStatus: odm_model.ProductReleaseRejected,
			})
		if err != nil {
			return err
		}
		if affected == 0 {
			return fmt.Errorf("发版状态已经发生变化")
		}

		affected, err = db.GetEngine(txCtx).
			Where(
				"id = ? AND active_release_id = ?",
				release.ProductVersionID,
				releaseID,
			).
			Cols("active_release_id").
			Update(&odm_model.ProductVersion{
				ActiveReleaseID: 0,
			})
		if err != nil {
			return err
		}
		if affected == 0 {
			return fmt.Errorf("发版已拒绝，但版本锁定状态更新失败")
		}

		return nil
	})
}

// HasActiveProductRelease checks whether a version has an active release.
func HasActiveProductRelease(
	ctx context.Context,
	versionID int64,
) (bool, error) {
	version := new(odm_model.ProductVersion)

	has, err := db.GetEngine(ctx).
		ID(versionID).
		Get(version)
	if err != nil {
		return false, err
	}
	if !has {
		return false, fmt.Errorf("产品版本不存在")
	}

	return version.ActiveReleaseID > 0, nil
}
