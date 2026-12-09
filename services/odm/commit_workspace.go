// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"path"
	"strings"
	"time"

	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	git_module "gitea.dev/modules/git"
)

// GetOrCreateCommitWorkspace returns the active workspace
// for the given user and product version.
// A workspace is created when none exists.
func getOrCreateCommitWorkspace(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
) (*odm_model.CommitWorkspace, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("无效的当前用户")
	}

	if productID <= 0 || versionID <= 0 {
		return nil, fmt.Errorf("产品或产品版本参数不正确")
	}

	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return nil, err
	}

	// 1. Load product.
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return nil, fmt.Errorf("读取产品失败: %w", err)
	}

	// 2. Load product version and verify ownership.
	version := new(odm_model.ProductVersion)
	has, err := db.GetEngine(ctx).
		Where("id = ? AND product_id = ?", versionID, productID).
		Get(version)
	if err != nil {
		return nil, fmt.Errorf("读取产品版本失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("产品版本不存在或不属于当前产品")
	}

	if !product.HasRepository() || !version.HasBranch() {
		return nil, fmt.Errorf("产品或方案尚未绑定工程仓库或分支，不能创建工作区")
	}

	// 3. Load the real repository.
	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return nil, fmt.Errorf("读取产品工程仓库失败: %w", err)
	}

	// 4. Verify that the product version is linked to a real branch.
	branch, err := git_model.GetBranchExisting(
		ctx,
		repo.ID,
		version.BranchName,
	)
	if err != nil {
		return nil, fmt.Errorf("读取产品研发分支失败: %w", err)
	}

	if branch.ID != version.BranchID {
		return nil, fmt.Errorf("产品版本与研发分支关联不一致")
	}

	if branch.CommitID == "" {
		return nil, fmt.Errorf("当前研发分支尚无有效 Commit")
	}

	// The version activity pointer is authoritative. Never select an arbitrary
	// historical row by status: completed rows remain in history indefinitely.
	if version.ActiveWorkspaceID != 0 {
		active := new(odm_model.CommitWorkspace)
		has, err := db.GetEngine(ctx).ID(version.ActiveWorkspaceID).Get(active)
		if err != nil {
			return nil, fmt.Errorf("读取产品版本活动工作区失败: %w", err)
		}
		if !has || active.ProductVersionID != versionID || active.ProductID != productID {
			return nil, fmt.Errorf("产品版本活动工作区指针不一致，拒绝自动创建工作区")
		}
		if active.OwnerUserID != doer.ID {
			return nil, fmt.Errorf("当前产品版本有其他成员正在提交或恢复工程变更")
		}
		return nil, fmt.Errorf("当前存在活动工程变更工作区（状态：%s），请先完成恢复或审批", active.Status)
	}

	// A legacy active state without the durable pointer is ambiguous. Fail
	// closed rather than picking the newest/first row or clearing its history.
	legacyActive := make([]*odm_model.CommitWorkspace, 0)
	if err := db.GetEngine(ctx).
		Where("product_id = ? AND product_version_id = ?", productID, versionID).
		In("status", ODMWorkspaceStatusCommitting, ODMWorkspaceStatusRecoveryRequired, "pending_approval", "approved_pending_commit").
		Asc("id").Find(&legacyActive); err != nil {
		return nil, fmt.Errorf("检查历史活动工作区失败: %w", err)
	}
	if len(legacyActive) > 0 {
		return nil, fmt.Errorf("发现%d条未绑定活动指针的历史工作区，请逐条核查后恢复；系统不会猜测归属", len(legacyActive))
	}

	// 5. Find the existing active workspace.
	workspace := new(odm_model.CommitWorkspace)

	has, err = db.GetEngine(ctx).
		Where(
			"product_id = ? AND product_version_id = ? AND owner_user_id = ? AND status = ?",
			productID,
			versionID,
			doer.ID,
			"open",
		).
		Get(workspace)
	if err != nil {
		return nil, fmt.Errorf("读取待提交工作区失败: %w", err)
	}

	if has {
		// Ensure the workspace still belongs to the expected repository
		// and branch.
		if workspace.RepoID != repo.ID ||
			workspace.BranchName != version.BranchName {
			return nil, fmt.Errorf("待提交工作区与当前产品版本不一致")
		}

		return workspace, nil
	}

	// 6. Create a new workspace.
	workspace = &odm_model.CommitWorkspace{
		WorkspaceUUID:    uuid.New().String(),
		ProductID:        productID,
		ProductVersionID: versionID,
		RepoID:           repo.ID,
		OwnerUserID:      doer.ID,
		BranchName:       version.BranchName,
		BaseCommitID:     branch.CommitID,
		ChangesJSON:      "[]",
		Status:           "open",
		ExpiresAt:        time.Now().Add(24 * time.Hour),
	}

	if _, err := db.GetEngine(ctx).Insert(workspace); err != nil {
		return nil, fmt.Errorf("创建待提交工作区失败: %w", err)
	}

	return workspace, nil
}

// GetCommitWorkspace returns an existing workspace belonging to the user.
func GetCommitWorkspace(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
) (*odm_model.CommitWorkspace, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("无效的当前用户")
	}

	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return nil, err
	}

	workspace := new(odm_model.CommitWorkspace)

	has, err := db.GetEngine(ctx).
		Where(
			"product_id = ? AND product_version_id = ? AND owner_user_id = ?",
			productID,
			versionID,
			doer.ID,
		).
		And("status = ?", "open").
		Get(workspace)
	if err != nil {
		return nil, fmt.Errorf("读取待提交工作区失败: %w", err)
	}

	if !has {
		return nil, fmt.Errorf("当前没有待提交工作区")
	}

	return workspace, nil
}

// CommitWorkspaceChange represents one pending file operation.
type CommitWorkspaceChange struct {
	Path          string `json:"path"`
	Operation     string `json:"operation"`
	UploadUUID    string `json:"upload_uuid"`
	ContentSHA256 string `json:"content_sha256,omitempty"`
	BaseBlobSHA   string `json:"base_blob_sha"`
	Size          int64  `json:"size"`
}

// loadWorkspaceChanges decodes the current workspace file list.
func loadWorkspaceChanges(
	workspace *odm_model.CommitWorkspace,
) ([]CommitWorkspaceChange, error) {
	if workspace == nil {
		return nil, fmt.Errorf("工作区不存在")
	}

	changes := make([]CommitWorkspaceChange, 0)

	if workspace.ChangesJSON == "" {
		return changes, nil
	}

	if err := json.Unmarshal(
		[]byte(workspace.ChangesJSON),
		&changes,
	); err != nil {
		return nil, fmt.Errorf("解析工作区文件清单失败: %w", err)
	}

	return changes, nil
}

// GetCommitWorkspaceFileChanges returns pending file changes
// for the current user's product version workspace.
// An empty slice is returned when no active workspace exists.
func GetCommitWorkspaceFileChanges(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
) ([]CommitWorkspaceChange, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("无效的当前用户")
	}

	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return nil, err
	}

	workspace := new(odm_model.CommitWorkspace)

	has, err := db.GetEngine(ctx).
		Where(
			"product_id = ? AND product_version_id = ? AND owner_user_id = ? AND status = ?",
			productID,
			versionID,
			doer.ID,
			"open",
		).
		Get(workspace)
	if err != nil {
		return nil, fmt.Errorf("读取工程资料待变更工作区失败: %w", err)
	}

	if !has {
		return []CommitWorkspaceChange{}, nil
	}

	return loadWorkspaceChanges(workspace)
}

// saveWorkspaceChanges persists the current file list.
func saveWorkspaceChanges(
	ctx context.Context,
	workspace *odm_model.CommitWorkspace,
	changes []CommitWorkspaceChange,
) error {
	if !db.InTransaction(ctx) {
		return fmt.Errorf("文件变更必须在工作区CAS事务中保存")
	}
	data, err := json.Marshal(changes)
	if err != nil {
		return fmt.Errorf("序列化工作区文件清单失败: %w", err)
	}

	if workspace.ChangesJSON == string(data) {
		return nil
	}
	workspace.ChangesJSON = string(data)
	workspace.UpdatedAt = time.Now()

	affected, err := db.GetEngine(ctx).
		Where("id = ? AND workspace_revision = ? AND status = ?", workspace.ID, workspace.WorkspaceRevision, ODMWorkspaceStatusOpen).
		Cols("changes_json", "updated_at").
		Update(workspace)
	if err != nil {
		return fmt.Errorf("保存工作区文件清单失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("工作区不存在或已被删除")
	}

	return nil
}

// normalizeWorkspacePath validates and normalizes a Git file path.
func normalizeWorkspacePath(filePath string) (string, error) {
	filePath = strings.TrimSpace(filePath)
	if filePath == "" || strings.Contains(filePath, "\\") {
		return "", fmt.Errorf("文件路径不能为空或包含非法字符")
	}

	if strings.HasPrefix(filePath, "/") {
		return "", fmt.Errorf("不允许使用绝对路径")
	}

	cleanPath := path.Clean(filePath)
	if cleanPath == "." ||
		cleanPath == ".." ||
		strings.HasPrefix(cleanPath, "../") {
		return "", fmt.Errorf("文件路径不合法")
	}

	return cleanPath, nil
}

// RegisterWorkspaceUpload registers a newly uploaded file
// in the user's active workspace.
//
// The upload must be created by the current authenticated upload request.
// Do not expose arbitrary Upload UUID registration as a public endpoint.
func registerWorkspaceUpload(
	ctx context.Context,
	workspace *odm_model.CommitWorkspace,
	upload *repo_model.Upload,
	targetPath string,
	operation string,
	size int64,
) error {
	if upload == nil || upload.UUID == "" {
		return fmt.Errorf("上传文件无效")
	}

	if operation != "create" && operation != "update" {
		return fmt.Errorf("不支持的文件操作类型")
	}

	if size < 0 {
		return fmt.Errorf("文件大小不正确")
	}

	targetPath, err := normalizeWorkspacePath(targetPath)
	if err != nil {
		return err
	}

	// Verify that the upload record exists.
	storedUpload, err := repo_model.GetUploadByUUID(ctx, upload.UUID)
	if err != nil {
		return fmt.Errorf("读取临时上传文件失败: %w", err)
	}
	if storedUpload.ID != upload.ID {
		return fmt.Errorf("临时上传文件不匹配")
	}

	digest, err := workspaceUploadSHA256(ctx, upload.UUID)
	if err != nil {
		return err
	}

	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return err
	}

	found := false

	for i := range changes {
		if changes[i].Path != targetPath {
			continue
		}

		found = true

		changes[i].Operation = operation
		changes[i].UploadUUID = upload.UUID
		changes[i].Size = size
		changes[i].ContentSHA256 = digest
		break
	}

	if !found {
		changes = append(changes, CommitWorkspaceChange{
			Path:          targetPath,
			Operation:     operation,
			UploadUUID:    upload.UUID,
			Size:          size,
			ContentSHA256: digest,
		})
	}

	if err := saveWorkspaceChanges(ctx, workspace, changes); err != nil {
		return err
	}

	// Old uploads are cleaned by withWorkspaceEdit after commit.

	return nil
}

func registerWorkspaceDelete(
	ctx context.Context,
	workspace *odm_model.CommitWorkspace,
	filePath string,
) error {
	filePath, err := normalizeWorkspacePath(filePath)
	if err != nil {
		return err
	}

	if strings.Contains(filePath, "/") {
		return fmt.Errorf("当前只支持仓库根目录文件")
	}

	if workspace.RepoID <= 0 || strings.TrimSpace(workspace.BranchName) == "" {
		return fmt.Errorf("工作区没有有效的工程仓库或分支")
	}
	repo, err := repo_model.GetRepositoryByID(ctx, workspace.RepoID)
	if err != nil {
		return err
	}

	gitRepo, err := git_module.OpenRepository(ctx, repo)
	if err != nil {
		return err
	}
	defer gitRepo.Close()

	commit, err := gitRepo.GetBranchCommit(ctx, workspace.BranchName)
	if err != nil {
		return err
	}

	entry, err := commit.GetTreeEntryByPath(ctx, gitRepo, filePath)
	if err != nil {
		return fmt.Errorf("原文件不存在: %w", err)
	}

	if entry.IsDir() {
		return fmt.Errorf("不能直接删除目录")
	}

	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return err
	}

	filtered := make([]CommitWorkspaceChange, 0, len(changes)+1)
	var existingDelete bool
	var cancelCreate bool

	for _, change := range changes {
		if change.Path != filePath {
			filtered = append(filtered, change)
			continue
		}

		switch change.Operation {
		case "create":
			// 新增后尚未提交：直接取消新增。
			cancelCreate = true
		case "delete":
			existingDelete = true
			filtered = append(filtered, change)
		case "update":
			// 替换后又删除：恢复为删除原文件。
		default:
			return fmt.Errorf("不支持的待提交操作: %s", change.Operation)
		}
	}

	if !cancelCreate && !existingDelete {
		filtered = append(filtered, CommitWorkspaceChange{
			Path:        filePath,
			Operation:   "delete",
			BaseBlobSHA: entry.ID.String(),
		})
	}

	if err := saveWorkspaceChanges(ctx, workspace, filtered); err != nil {
		return err
	}

	if cancelCreate {
		return nil
	}

	return nil
}

// RemoveWorkspaceChange removes one pending file operation.
// It does not modify the actual Git branch.
func removeWorkspaceChange(
	ctx context.Context,
	workspace *odm_model.CommitWorkspace,
	targetPath string,
) error {
	targetPath, err := normalizeWorkspacePath(targetPath)
	if err != nil {
		return err
	}

	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return err
	}

	filtered := make([]CommitWorkspaceChange, 0, len(changes))
	found := false

	for _, change := range changes {
		if change.Path == targetPath {
			found = true

			continue
		}
		filtered = append(filtered, change)
	}

	if !found {
		return fmt.Errorf("待提交文件不存在")
	}

	if err := saveWorkspaceChanges(ctx, workspace, filtered); err != nil {
		return err
	}

	return nil
}

// GetCommitWorkspaceForDisplay returns an existing recovery workspace
// first, otherwise returns or creates the normal open workspace.
func GetCommitWorkspaceForDisplay(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
) (*odm_model.CommitWorkspace, []CommitWorkspaceChange, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, nil, fmt.Errorf("无效的当前用户")
	}
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return nil, nil, err
	}

	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil {
		return nil, nil, err
	}
	if version.ProductID != productID {
		return nil, nil, fmt.Errorf("产品版本不属于当前产品")
	}

	var workspace *odm_model.CommitWorkspace
	if version.ActiveWorkspaceID != 0 {
		workspace = new(odm_model.CommitWorkspace)
		has, err := db.GetEngine(ctx).ID(version.ActiveWorkspaceID).Get(workspace)
		if err != nil {
			return nil, nil, fmt.Errorf("读取产品版本活动工作区失败: %w", err)
		}
		if !has || workspace.ProductID != productID || workspace.ProductVersionID != versionID {
			return nil, nil, fmt.Errorf("产品版本活动工作区指针不一致，拒绝显示其他批次")
		}
		if workspace.OwnerUserID != doer.ID {
			return nil, nil, fmt.Errorf("当前产品版本有其他成员正在提交或恢复工程变更")
		}
		if workspace.Status == ODMWorkspaceStatusCompleted && workspace.CommitSHA != "" {
			// A completed row is terminal. If a stale activity pointer survived
			// older data or an interrupted cleanup, release only that exact slot.
			if err := odm_model.WithProductVersionCoordination(ctx, versionID, func(txCtx context.Context, current *odm_model.ProductVersion) error {
				if current.ActiveWorkspaceID == workspace.ID {
					return odm_model.ReleaseWorkspaceActivity(txCtx, versionID, workspace.ID)
				}
				if current.ActiveWorkspaceID != 0 {
					return odm_model.ErrWorkspaceConflict
				}
				return nil
			}); err != nil {
				return nil, nil, err
			}
			workspace, err = GetOrCreateCommitWorkspace(ctx, doer, productID, versionID)
			if err != nil {
				return nil, nil, err
			}
		}
	} else {
		// No active slot means historical completed rows are not recovery tasks.
		// Return/create only this user's open draft through the version coordinator.
		workspace, err = GetOrCreateCommitWorkspace(ctx, doer, productID, versionID)
		if err != nil {
			return nil, nil, err
		}
	}

	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return nil, nil, err
	}
	return workspace, changes, nil
}

// GetCommitWorkspaceChanges returns the workspace and its pending changes.

func GetCommitWorkspaceChanges(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
) (*odm_model.CommitWorkspace, []CommitWorkspaceChange, error) {
	return GetCommitWorkspaceForDisplay(
		ctx,
		doer,
		productID,
		versionID,
	)
}

// DetectWorkspaceFileOperation detects whether a root-level file
// should be created or updated in the product version branch.
func DetectWorkspaceFileOperation(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
	fileName string,
	expected WorkspaceExpectation,
) (string, error) {
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return "", err
	}
	fileName, err := normalizeWorkspacePath(fileName)
	if err != nil {
		return "", err
	}

	// Only root-level files are supported.
	if strings.Contains(fileName, "/") {
		return "", fmt.Errorf("当前只支持仓库根目录文件")
	}

	workspace, err := getExpectedWorkspace(ctx, doer, productID, versionID, expected)
	if err != nil {
		return "", err
	}

	if workspace.RepoID <= 0 || strings.TrimSpace(workspace.BranchName) == "" {
		return "", fmt.Errorf("工作区没有有效的工程仓库或分支")
	}
	repo, err := repo_model.GetRepositoryByID(ctx, workspace.RepoID)
	if err != nil {
		return "", err
	}

	gitRepo, err := git_module.OpenRepository(ctx, repo)
	if err != nil {
		return "", fmt.Errorf("打开产品仓库失败: %w", err)
	}
	defer gitRepo.Close()

	commit, err := gitRepo.GetBranchCommit(ctx, workspace.BranchName)
	if err != nil {
		return "", fmt.Errorf("读取产品版本文件树失败: %w", err)
	}

	entry, err := commit.GetTreeEntryByPath(ctx, gitRepo, fileName)
	if err != nil {
		if git_module.IsErrNotExist(err) {
			return "create", nil
		}
		return "", fmt.Errorf("检查文件是否存在失败: %w", err)
	}

	if entry.IsDir() {
		return "", fmt.Errorf("文件名与仓库现有目录冲突: %s", fileName)
	}

	return "update", nil
}

const (
	ODMWorkspaceStatusOpen             = "open"
	ODMWorkspaceStatusCommitting       = "committing"
	ODMWorkspaceStatusRecoveryRequired = "recovery_required"
	ODMWorkspaceStatusCompleted        = "completed"
)

// workspaceCommitMarker uniquely identifies one workspace commit.
func workspaceCommitMarker(workspaceUUID string) string {
	return "ODM-Workspace: " + workspaceUUID
}

// findWorkspaceCommitSHA searches the branch history for the unique
// workspace marker. It never creates a Git commit.
func findWorkspaceCommitSHA(
	ctx context.Context,
	repo *repo_model.Repository,
	branchName string,
	workspaceUUID string,
) (string, error) {
	if repo == nil || workspaceUUID == "" {
		return "", fmt.Errorf("仓库或工作区UUID无效")
	}

	gitRepo, err := git_module.OpenRepository(ctx, repo)
	if err != nil {
		return "", fmt.Errorf("打开Git仓库失败: %w", err)
	}
	defer gitRepo.Close()

	head, err := gitRepo.GetBranchCommit(ctx, branchName)
	if err != nil {
		return "", fmt.Errorf("读取Git分支提交失败: %w", err)
	}

	matches, err := head.SearchCommits(
		ctx,
		gitRepo,
		git_module.SearchCommitsOptions{
			Keywords: []string{
				workspaceCommitMarker(workspaceUUID),
			},
		},
	)
	if err != nil {
		return "", fmt.Errorf("搜索工作区Git提交失败: %w", err)
	}

	for _, commit := range matches {
		if strings.Contains(
			commit.MessageUTF8(),
			workspaceCommitMarker(workspaceUUID),
		) {
			return commit.ID.String(), nil
		}
	}

	return "", nil
}

// IsValidODMChangeType reports whether a submitted change type is supported by the formal form.
func IsValidODMChangeType(changeType string) bool {
	switch strings.TrimSpace(changeType) {
	case "配方调整", "包装变更", "工艺优化", "资料完善", "问题修正", "其他":
		return true
	default:
		return false
	}
}
