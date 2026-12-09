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
	user_model "gitea.dev/models/user"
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

// ListReadableProductReleases returns release records visible through the
// product relation and configured release data scope.
func ListReadableProductReleases(
	ctx context.Context,
	doer *user_model.User,
	versionID int64,
) ([]*odm_model.ProductRelease, error) {
	if versionID <= 0 {
		return nil, fmt.Errorf("方案 ID 无效")
	}

	items := make([]*odm_model.ProductRelease, 0)
	visible, err := CanReadProductVersionData(ctx, doer, versionID)
	if err != nil || !visible {
		return items, err
	}
	scope, err := DataScopeCond(ctx, doer, "product_release")
	if err != nil {
		return nil, err
	}
	query := db.GetEngine(ctx).Where("product_version_id = ?", versionID)
	if scope != nil {
		query = query.Where(scope)
	}
	err = query.Desc("created_at").Desc("id").Find(&items)
	return items, err
}

// CreateProductRelease creates an immutable release candidate.
func createProductRelease(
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
		return nil, fmt.Errorf("版本号格式不正确")
	}

	version := new(odm_model.ProductVersion)
	has, err := db.GetEngine(ctx).
		Where("id = ? AND product_id = ?", versionID, productID).
		Get(version)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("产品方案不存在")
	}

	allowed, accessErr := canReadProductVersionAsUser(ctx, userID, versionID)
	if accessErr != nil {
		return nil, accessErr
	}
	if !allowed {
		return nil, fmt.Errorf("没有该方案的工程权限")
	}

	if !version.HasBranch() {
		return nil, fmt.Errorf("方案尚未绑定工程分支，不能发版")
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
			"pending_approval",
			"approved_pending_commit",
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

		drafts, err := WorkspaceMaterialDrafts(workspace)
		if err != nil {
			return nil, err
		}
		if len(changes) > 0 || len(drafts) > 0 {
			return nil, fmt.Errorf(
				"当前存在未提交的工程资料变更，不能创建发版任务",
			)
		}
	}

	// 发版资格是产品版本级检查，必须覆盖所有Workspace及未归属的历史记录。
	pendingBOMCount, err := odm_model.CountPendingBOMUpdateRecords(ctx, versionID)
	if err != nil {
		return nil, err
	}
	if pendingBOMCount > 0 {
		return nil, fmt.Errorf(
			"当前存在%d条未提交或正在提交的BOM变更，不能创建发版任务",
			pendingBOMCount,
		)
	}

	// T11 发布门禁：所有 BOM 物料须有可用的有效单价，且至少有一个有效的
	// MOQ 价格档；同时生成成本与价格档快照，随发版记录一起固化。
	unitCost, costSnapshot, releaseTiers, err := buildReleaseCost(ctx, versionID)
	if err != nil {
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

	if !product.HasRepository() {
		return nil, fmt.Errorf("产品尚未绑定工程仓库，不能发版")
	}
	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return nil, err
	}

	if repo.ID <= 0 {
		return nil, fmt.Errorf("产品工程资料库不存在")
	}

	gitRepo, err := git_module.OpenRepository(ctx, repo)
	if err != nil {
		return nil, fmt.Errorf("读取产品工程资料失败: %w", err)
	}
	defer gitRepo.Close()

	if gitRepo.IsTagExist(ctx, tagName) {
		return nil, fmt.Errorf("版本号已存在: %s", tagName)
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
		return nil, fmt.Errorf("方案与工程资料状态不一致")
	}

	release := &odm_model.ProductRelease{
		ProductVersionID: versionID,
		RepoID:           repo.ID,
		ReleaseVersion:   tagName,
		GitTag:           tagName,
		CommitSHA:        branch.CommitID,
		BOMSnapshot:      string(snapshot),
		UnitCost:         unitCost,
		CostSnapshot:     costSnapshot,
		ReleaseStatus:    odm_model.ProductReleasePendingApproval,
		CreatedBy:        userID,
	}
	if version.SchemaVersion > 0 {
		release.SchemaCategoryID = versionSchemaCategoryID(product, version)
		release.SchemaVersion = version.SchemaVersion
		release.ExtJSON = version.ExtJSON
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
			return fmt.Errorf("产品方案不存在")
		}

		if current.ActiveReleaseID != 0 {
			return fmt.Errorf("已有发版任务进行中")
		}

		if _, err := db.GetEngine(txCtx).Insert(release); err != nil {
			return fmt.Errorf("创建发版记录失败: %w", err)
		}

		for _, tier := range releaseTiers {
			tier.ReleaseID = release.ID
			if _, err := db.GetEngine(txCtx).Insert(tier); err != nil {
				return fmt.Errorf("保存发布价格档快照失败: %w", err)
			}
		}

		affected, err := db.GetEngine(txCtx).
			Where("id = ? AND active_release_id = 0 AND active_workspace_id = 0", versionID).
			Cols("active_release_id").
			Update(&odm_model.ProductVersion{
				ActiveReleaseID: release.ID,
			})
		if err != nil {
			return err
		}
		if affected == 0 {
			return fmt.Errorf("方案已被其他发布任务锁定")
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
func approveProductRelease(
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

	allowed, accessErr := canReadProductVersionAsUser(ctx, approverID, release.ProductVersionID)
	if accessErr != nil {
		return accessErr
	}
	if !allowed {
		return fmt.Errorf("没有该方案的审批权限")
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
		return fmt.Errorf("产品方案不存在")
	}

	if release.ReleaseStatus == odm_model.ProductReleaseReleased {
		return SyncProductCurrentRelease(ctx, version.ProductID, release.ID)
	}

	if version.ActiveReleaseID != release.ID {
		return fmt.Errorf("发版任务与方案锁定状态不一致")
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
			return fmt.Errorf("已有版本的工程资料与本次发布不一致")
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
			return fmt.Errorf("生成正式版本失败: %w", err)
		}

		tag, err := gitRepo.GetTag(ctx, release.GitTag)
		if err != nil {
			return fmt.Errorf("验证正式版本失败: %w", err)
		}

		if tag.Type != "tag" || tag.Object.String() != release.CommitSHA {
			return fmt.Errorf("正式版本的工程资料验证失败")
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
			return SyncProductCurrentRelease(txCtx, version.ProductID, releaseID)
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
			return fmt.Errorf("发版完成，但方案锁定状态更新失败")
		}

		return SyncProductCurrentRelease(txCtx, version.ProductID, releaseID)
	})
}

// RejectProductRelease rejects a release and unlocks the version.
// Pending file and BOM changes are deliberately preserved.
func rejectProductRelease(
	ctx context.Context,
	releaseID int64,
	actorID int64,
) error {
	release, err := GetProductReleaseByID(ctx, releaseID)
	if err != nil {
		return err
	}

	allowed, accessErr := canReadProductVersionAsUser(ctx, actorID, release.ProductVersionID)
	if accessErr != nil {
		return accessErr
	}
	if !allowed {
		return fmt.Errorf("没有该方案的审批权限")
	}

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
			return fmt.Errorf("发版已拒绝，但方案锁定状态更新失败")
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
		return false, fmt.Errorf("产品方案不存在")
	}

	return version.ActiveReleaseID > 0, nil
}

// Release snapshot capture and activity acquisition share the same version row
// lock as workspace edits, freezing, execution and recovery.
func CreateProductRelease(ctx context.Context, productID, versionID int64, tagName string, userID int64) (*odm_model.ProductRelease, error) {
	if err := ensureBOMVersionWriter(ctx, versionID, userID); err != nil {
		return nil, err
	}
	var release *odm_model.ProductRelease
	err := odm_model.WithProductVersionCoordination(ctx, versionID, func(txCtx context.Context, version *odm_model.ProductVersion) error {
		if version.ProductID != productID || version.ActiveWorkspaceID != 0 {
			return fmt.Errorf("当前方案有审批、提交或恢复活动批次，不能发版")
		}
		var err error
		release, err = createProductRelease(txCtx, productID, versionID, tagName, userID)
		return err
	})
	return release, err
}

func ApproveProductRelease(ctx context.Context, releaseID, approverID int64) error {
	release, err := GetProductReleaseByID(ctx, releaseID)
	if err != nil {
		return err
	}
	if err := ensureBOMVersionWriter(ctx, release.ProductVersionID, approverID); err != nil {
		return err
	}
	return odm_model.WithProductVersionCoordination(ctx, release.ProductVersionID, func(txCtx context.Context, version *odm_model.ProductVersion) error {
		if version.ActiveWorkspaceID != 0 {
			return fmt.Errorf("当前方案存在工程活动批次，拒绝发布")
		}
		return approveProductRelease(txCtx, releaseID, approverID)
	})
}

func RejectProductRelease(ctx context.Context, releaseID, actorID int64) error {
	release, err := GetProductReleaseByID(ctx, releaseID)
	if err != nil {
		return err
	}
	if err := ensureBOMVersionWriter(ctx, release.ProductVersionID, actorID); err != nil {
		return err
	}
	return odm_model.WithProductVersionCoordination(ctx, release.ProductVersionID, func(txCtx context.Context, version *odm_model.ProductVersion) error {
		if version.ActiveWorkspaceID != 0 {
			return fmt.Errorf("当前方案存在工程活动批次，拒绝操作")
		}
		// Tag may have succeeded before an earlier DB failure. Do not unlock that
		// candidate as rejected; use its existing approval retry/recovery path.
		repo, err := repo_model.GetRepositoryByID(txCtx, release.RepoID)
		if err != nil {
			return err
		}
		gitRepo, err := git_module.OpenRepository(txCtx, repo)
		if err != nil {
			return err
		}
		exists := gitRepo.IsTagExist(txCtx, release.GitTag)
		_ = gitRepo.Close()
		if exists {
			return fmt.Errorf("正式版本已生成，请恢复发布结果，不能拒绝并解除版本锁定")
		}
		return rejectProductRelease(txCtx, releaseID, actorID)
	})
}
