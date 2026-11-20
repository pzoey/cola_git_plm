// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"strings"
	"time"
	"github.com/google/uuid"

	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	git_module "gitea.dev/modules/git"
	"gitea.dev/modules/log"
	files_service "gitea.dev/services/repository/files"
)

// GetOrCreateCommitWorkspace returns the active workspace
// for the given user and product version.
// A workspace is created when none exists.
func GetOrCreateCommitWorkspace(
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

	// 异常工作区必须优先恢复，不能再创建新的open工作区。
	recoveryWorkspace := new(odm_model.CommitWorkspace)

	hasRecovery, err := db.GetEngine(ctx).
		Where(
			"product_id = ? AND product_version_id = ? AND owner_user_id = ?",
			productID,
			versionID,
			doer.ID,
		).
		In("status",
			ODMWorkspaceStatusCommitting,
			ODMWorkspaceStatusRecoveryRequired,
		).
		Get(recoveryWorkspace)
	if err != nil {
		return nil, fmt.Errorf("检查异常工作区失败: %w", err)
	}

	if hasRecovery {
		return nil, fmt.Errorf(
			"当前存在异常工程变更工作区（状态：%s），请先执行恢复",
			recoveryWorkspace.Status,
		)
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
	Path        string `json:"path"`
	Operation   string `json:"operation"`
	UploadUUID  string `json:"upload_uuid"`
	BaseBlobSHA string `json:"base_blob_sha"`
	Size        int64  `json:"size"`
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
	data, err := json.Marshal(changes)
	if err != nil {
		return fmt.Errorf("序列化工作区文件清单失败: %w", err)
	}

	workspace.ChangesJSON = string(data)
	workspace.UpdatedAt = time.Now()

	affected, err := db.GetEngine(ctx).
		ID(workspace.ID).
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
func RegisterWorkspaceUpload(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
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

	workspace, err := GetOrCreateCommitWorkspace(
		ctx,
		doer,
		productID,
		versionID,
	)
	if err != nil {
		return err
	}

	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return err
	}

	var oldUploadUUID string
	found := false

	for i := range changes {
		if changes[i].Path != targetPath {
			continue
		}

		found = true
		oldUploadUUID = changes[i].UploadUUID

		changes[i].Operation = operation
		changes[i].UploadUUID = upload.UUID
		changes[i].Size = size
		break
	}

	if !found {
		changes = append(changes, CommitWorkspaceChange{
			Path:       targetPath,
			Operation:  operation,
			UploadUUID: upload.UUID,
			Size:       size,
		})
	}

	if err := saveWorkspaceChanges(ctx, workspace, changes); err != nil {
		return err
	}

	// Remove the replaced temporary upload only after the
	// workspace record has been saved successfully.
	if oldUploadUUID != "" && oldUploadUUID != upload.UUID {
		if err := repo_model.DeleteUploadByUUID(ctx, oldUploadUUID); err != nil {
			return fmt.Errorf("工作区已更新，但旧临时文件清理失败: %w", err)
		}
	}

	return nil
}

func RegisterWorkspaceDelete(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
	filePath string,
) error {
	filePath, err := normalizeWorkspacePath(filePath)
	if err != nil {
		return err
	}

	if strings.Contains(filePath, "/") {
		return fmt.Errorf("当前只支持仓库根目录文件")
	}

	workspace, err := GetOrCreateCommitWorkspace(
		ctx, doer, productID, versionID,
	)
	if err != nil {
		return err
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
	var oldUploadUUID string
	var existingDelete bool
	var cancelCreate bool

	for _, change := range changes {
		if change.Path != filePath {
			filtered = append(filtered, change)
			continue
		}

		oldUploadUUID = change.UploadUUID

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

	if oldUploadUUID != "" {
		if err := repo_model.DeleteUploadByUUID(ctx, oldUploadUUID); err != nil {
			return fmt.Errorf("删除操作已登记，但临时文件清理失败: %w", err)
		}
	}

	if cancelCreate {
		return nil
	}

	return nil
}

// RemoveWorkspaceChange removes one pending file operation.
// It does not modify the actual Git branch.
func RemoveWorkspaceChange(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
	targetPath string,
) error {
	targetPath, err := normalizeWorkspacePath(targetPath)
	if err != nil {
		return err
	}

	workspace, err := GetCommitWorkspace(
		ctx,
		doer,
		productID,
		versionID,
	)
	if err != nil {
		return err
	}

	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return err
	}

	filtered := make([]CommitWorkspaceChange, 0, len(changes))
	var removedUploadUUID string
	found := false

	for _, change := range changes {
		if change.Path == targetPath {
			found = true
			removedUploadUUID = change.UploadUUID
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

	if removedUploadUUID != "" {
		if err := repo_model.DeleteUploadByUUID(ctx, removedUploadUUID); err != nil {
			return fmt.Errorf("工作区记录已移除，但临时文件清理失败: %w", err)
		}
	}

	return nil
}

// DiscardCommitWorkspace discards the active workspace
// and removes its temporary uploaded files.
func DiscardCommitWorkspace(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
) error {
	workspace, err := GetCommitWorkspace(
		ctx,
		doer,
		productID,
		versionID,
	)
	if err != nil {
		return err
	}

	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return err
	}

	// Delete the workspace first. The Git branch is never changed here.
	if _, err := db.GetEngine(ctx).ID(workspace.ID).Delete(workspace); err != nil {
		return fmt.Errorf("放弃工作区失败: %w", err)
	}

	for _, change := range changes {
		if change.UploadUUID == "" {
			continue
		}
		if err := repo_model.DeleteUploadByUUID(ctx, change.UploadUUID); err != nil {
			return fmt.Errorf("工作区已放弃，但临时文件清理失败: %w", err)
		}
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

	workspace := new(odm_model.CommitWorkspace)

	// 异常工作区优先展示，禁止自动创建新的工作区。
	has, err := db.GetEngine(ctx).
		Where(
			"product_id = ? AND product_version_id = ? AND owner_user_id = ?",
			productID,
			versionID,
			doer.ID,
		).
		In("status",
			ODMWorkspaceStatusCommitting,
			ODMWorkspaceStatusRecoveryRequired,
		).
		Get(workspace)
	if err != nil {
		return nil, nil, fmt.Errorf("读取异常工作区失败: %w", err)
	}

	if !has {
		workspace, err = GetOrCreateCommitWorkspace(
			ctx,
			doer,
			productID,
			versionID,
		)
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
) (string, error) {
	fileName, err := normalizeWorkspacePath(fileName)
	if err != nil {
		return "", err
	}

	// Only root-level files are supported.
	if strings.Contains(fileName, "/") {
		return "", fmt.Errorf("当前只支持仓库根目录文件")
	}

	workspace, err := GetOrCreateCommitWorkspace(
		ctx, doer, productID, versionID,
	)
	if err != nil {
		return "", err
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

// persistWorkspaceCommitSHA atomically persists the Git SHA
// and the BOM records' corresponding SHA.
func persistWorkspaceCommitSHA(
	ctx context.Context,
	workspace *odm_model.CommitWorkspace,
	commitSHA string,
) error {
	if workspace == nil || workspace.ID <= 0 || commitSHA == "" {
		return fmt.Errorf("工作区或Commit SHA无效")
	}

	return db.WithTx(ctx, func(txCtx context.Context) error {
		if err := odm_model.PersistCommittingBOMCommitSHA(
			txCtx,
			workspace.ProductVersionID,
			workspace.WorkspaceUUID,
			commitSHA,
		); err != nil {
			return err
		}

		affected, err := db.GetEngine(txCtx).
			Where(
				"id = ? AND status IN (?, ?)",
				workspace.ID,
				ODMWorkspaceStatusCommitting,
				ODMWorkspaceStatusRecoveryRequired,
			).
			Cols("commit_sha", "status").
			Update(&odm_model.CommitWorkspace{
				CommitSHA: commitSHA,
				Status:    ODMWorkspaceStatusRecoveryRequired,
			})
		if err != nil {
			return fmt.Errorf("持久化工作区Commit SHA失败: %w", err)
		}
		if affected == 0 {
			return fmt.Errorf("工作区状态不允许保存Commit SHA")
		}

		return nil
	})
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

// CommitODMWorkspace submits all pending workspace changes
// as one Git commit.

func CommitODMWorkspace(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
	title string,
	changeType string,
	reason string,
	description string,
) (string, error) {
	title = strings.TrimSpace(title)
	changeType = strings.TrimSpace(changeType)
	reason = strings.TrimSpace(reason)
	description = strings.TrimSpace(description)

	if doer == nil || doer.ID <= 0 {
		return "", fmt.Errorf("无效的当前用户")
	}
	if title == "" || changeType == "" || reason == "" {
		return "", fmt.Errorf("变更标题、变更类型和原因不能为空")
	}
	if !IsValidODMChangeType(changeType) {
		return "", fmt.Errorf("不支持的工程变更类型：%s", changeType)
	}

	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return "", err
	}

	// 发版审批期间禁止工程 Commit。
	version := new(odm_model.ProductVersion)

	has, err := db.GetEngine(ctx).
		ID(versionID).
		Get(version)
	if err != nil {
		return "", err
	}
	if !has {
		return "", fmt.Errorf("产品版本不存在")
	}

	if version.ActiveReleaseID > 0 {
		return "", fmt.Errorf(
			"已有发版任务进行中，当前变更未纳入该版本，暂不允许提交",
		)
	}

	// 1. 读取工作区。
	workspace, err := GetCommitWorkspace(ctx, doer, productID, versionID)
	if err != nil {
		return "", err
	}

	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return "", err
	}

	bomPending, err := odm_model.ListPendingBOMUpdateRecords(ctx, versionID, workspace.WorkspaceUUID)
	if err != nil {
		return "", err
	}
	if count, countErr := odm_model.CountUnassignedPendingBOMUpdateRecords(ctx, versionID); countErr != nil {
		return "", fmt.Errorf("检查历史未归属BOM变更失败: %w", countErr)
	} else if count > 0 {
		return "", fmt.Errorf("发现%d条历史待变更BOM记录没有Workspace归属，系统不会猜测归属或将其纳入本次提交", count)
	}
	if len(changes) == 0 && len(bomPending) == 0 {
		return "", fmt.Errorf("当前没有待提交的工程变更")
	}

	// 2. 校验 BOM before_data。
	if err := ValidatePendingBOMChanges(ctx, versionID, workspace.WorkspaceUUID); err != nil {
		return "", fmt.Errorf("BOM一致性校验失败: %w", err)
	}

	// 3. 校验产品和版本。
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return "", err
	}

	version = new(odm_model.ProductVersion)
	has, err = db.GetEngine(ctx).
		Where("id = ? AND product_id = ?", versionID, productID).
		Get(version)
	if err != nil {
		return "", err
	}
	if !has {
		return "", fmt.Errorf("产品版本不存在")
	}

	if version.BranchName != workspace.BranchName {
		return "", fmt.Errorf("产品版本与工作区Branch不一致")
	}

	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return "", err
	}
	if repo.ID != workspace.RepoID {
		return "", fmt.Errorf("工作区Repository不匹配")
	}

	// 5. 校验分支HEAD。
	branch, err := git_model.GetBranchExisting(ctx, repo.ID, workspace.BranchName)
	if err != nil {
		return "", err
	}
	if branch.ID != version.BranchID {
		return "", fmt.Errorf("产品版本Branch关联不一致")
	}
	if branch.CommitID != workspace.BaseCommitID {
		return "", fmt.Errorf("Branch已发生变化，请重新加载工作区后再提交")
	}

	// 6. 构建Git文件操作。
	files := make([]*files_service.ChangeRepoFile, 0, len(changes))
	seenPaths := make(map[string]bool)
	openedFiles := make([]*os.File, 0, len(changes))

	defer func() {
		for _, file := range openedFiles {
			_ = file.Close()
		}
	}()

	for _, change := range changes {
		targetPath, err := normalizeWorkspacePath(change.Path)
		if err != nil {
			return "", err
		}
		if seenPaths[targetPath] {
			return "", fmt.Errorf("存在重复文件路径: %s", targetPath)
		}
		seenPaths[targetPath] = true

		switch change.Operation {
		case "create", "update":
			if change.UploadUUID == "" {
				return "", fmt.Errorf("文件缺少上传记录: %s", targetPath)
			}

			upload, err := repo_model.GetUploadByUUID(ctx, change.UploadUUID)
			if err != nil {
				return "", fmt.Errorf("读取上传文件失败 %s: %w", targetPath, err)
			}

			file, err := os.Open(upload.LocalPath())
			if err != nil {
				return "", fmt.Errorf("打开上传文件失败 %s: %w", targetPath, err)
			}
			openedFiles = append(openedFiles, file)

			files = append(files, &files_service.ChangeRepoFile{
				Operation:     "upload",
				TreePath:      targetPath,
				SHA:           change.BaseBlobSHA,
				ContentReader: file,
			})

		case "delete":
			files = append(files, &files_service.ChangeRepoFile{
				Operation: "delete",
				TreePath:  targetPath,
				SHA:       change.BaseBlobSHA,
			})

		default:
			return "", fmt.Errorf("不支持的文件操作: %s", change.Operation)
		}
	}

	// 7. 构建带唯一工作区标识的Commit Message。
	message := title
	if changeType != "" {
		message += "\n\n变更类型：" + changeType
	}
	message += "\n\n变更原因：\n" + reason

	if description != "" {
		message += "\n\n变更说明：\n" + description
	}

	message += "\n\n产品版本：" + version.VersionCode

	message += "\n\n" + workspaceCommitMarker(workspace.WorkspaceUUID)

	// 8. 锁定工作区，并提前保存提交意图。
	affected, err := db.GetEngine(ctx).
		Where(
			"id = ? AND owner_user_id = ? AND status = ?",
			workspace.ID,
			doer.ID,
			ODMWorkspaceStatusOpen,
		).
		Cols("status", "commit_message").
		Update(&odm_model.CommitWorkspace{
			Status:        ODMWorkspaceStatusCommitting,
			CommitMessage: message,
		})
	if err != nil {
		return "", fmt.Errorf("锁定工作区失败: %w", err)
	}
	if affected == 0 {
		return "", fmt.Errorf("工作区已被提交或正在处理中")
	}

	workspace.Status = ODMWorkspaceStatusCommitting
	workspace.CommitMessage = message

	// 9. 锁定BOM变更。
	bomChanges, err := LockPendingBOMChanges(ctx, versionID, workspace.WorkspaceUUID)
	if err != nil {
		_, resetErr := db.GetEngine(ctx).
			Where(
				"id = ? AND status = ?",
				workspace.ID,
				ODMWorkspaceStatusCommitting,
			).
			Cols("status").
			Update(&odm_model.CommitWorkspace{
				Status: ODMWorkspaceStatusOpen,
			})
		if resetErr != nil {
			log.Error("恢复工作区状态失败: %v", resetErr)
		}
		return "", err
	}

	// 10. 执行一次Git Commit。
	result, commitErr := files_service.ChangeRepoFiles(
		ctx,
		repo,
		doer,
		&files_service.ChangeRepoFilesOptions{
			LastCommitID: workspace.BaseCommitID,
			OldBranch:    workspace.BranchName,
			NewBranch:    workspace.BranchName,
			Message:      message,
			Files:        files,
			ForcePush:    false,
		},
	)

	var commitSHA string

	if commitErr == nil {
		if result == nil || result.Commit == nil || result.Commit.SHA == "" {
			commitErr = fmt.Errorf("Git已返回成功，但没有返回有效Commit SHA")
		} else {
			commitSHA = result.Commit.SHA
		}
	}

	// 11. 如果Git操作返回异常，通过UUID搜索历史。
	// 绝不因为调用返回错误就直接重新Commit。
	if commitSHA == "" {
		foundSHA, searchErr := findWorkspaceCommitSHA(
			ctx,
			repo,
			workspace.BranchName,
			workspace.WorkspaceUUID,
		)
		if searchErr != nil {
			return "", fmt.Errorf(
				"Git提交结果无法确认，工作区已保留，请执行异常恢复: Commit错误=%v; 搜索错误=%w",
				commitErr,
				searchErr,
			)
		}

		if foundSHA != "" {
			commitSHA = foundSHA
		} else {
			// 没有找到标识提交，再确认Branch仍处于原始HEAD。
			currentBranch, branchErr := git_model.GetBranchExisting(
				ctx,
				repo.ID,
				workspace.BranchName,
			)
			if branchErr != nil {
				return "", fmt.Errorf(
					"无法确认Git提交结果，请执行异常恢复: %w",
					branchErr,
				)
			}

			if currentBranch.CommitID != workspace.BaseCommitID {
				return "", fmt.Errorf(
					"Git提交结果无法确认，Branch已变化，禁止重新Commit，请执行异常恢复",
				)
			}

			// 已确认本次提交没有进入分支，可以安全恢复待提交状态。
			if err := ResetCommittingBOMChanges(ctx, bomChanges); err != nil {
				return "", fmt.Errorf("恢复BOM状态失败: %w", err)
			}

			_, resetErr := db.GetEngine(ctx).
				Where(
					"id = ? AND status = ?",
					workspace.ID,
					ODMWorkspaceStatusCommitting,
				).
				Cols("status", "commit_message").
				Update(&odm_model.CommitWorkspace{
					Status:        ODMWorkspaceStatusOpen,
					CommitMessage: "",
				})
			if resetErr != nil {
				return "", fmt.Errorf("Git未提交，但恢复工作区失败: %w", resetErr)
			}

			if commitErr != nil {
				return "", fmt.Errorf("Git Commit失败: %w", commitErr)
			}
			return "", fmt.Errorf("Git没有产生预期Commit，请检查操作")
		}
	}

	// 12. 先持久化SHA，再应用正式BOM。
	if err := persistWorkspaceCommitSHA(
		ctx,
		workspace,
		commitSHA,
	); err != nil {
		return commitSHA, fmt.Errorf(
			"Git Commit已成功，但SHA持久化失败，请执行异常恢复，SHA=%s: %w",
			commitSHA,
			err,
		)
	}

	// 13. 应用正式BOM。
	if err := ApplyCommittedBOMChanges(
		ctx,
		versionID,
		workspace.WorkspaceUUID,
		commitSHA,
	); err != nil {
		return commitSHA, fmt.Errorf(
			"Git Commit已成功，但BOM应用失败，请执行异常恢复，SHA=%s: %w",
			commitSHA,
			err,
		)
	}

	// 14. 完成工作区，不删除恢复凭证。
	affected, err = db.GetEngine(ctx).
		Where(
			"id = ? AND commit_sha = ? AND status = ?",
			workspace.ID,
			commitSHA,
			ODMWorkspaceStatusRecoveryRequired,
		).
		Cols("status").
		Update(&odm_model.CommitWorkspace{
			Status: ODMWorkspaceStatusCompleted,
		})
	if err != nil {
		return commitSHA, fmt.Errorf("BOM已应用，但工作区完成状态保存失败: %w", err)
	}
	if affected == 0 {
		return commitSHA, fmt.Errorf("BOM已应用，但工作区状态发生变化")
	}

	// 15. 清理临时上传文件。
	for _, change := range changes {
		if change.UploadUUID == "" {
			continue
		}
		if err := repo_model.DeleteUploadByUUID(ctx, change.UploadUUID); err != nil {
			log.Error("清理工作区临时文件失败 UUID=%s: %v", change.UploadUUID, err)
		}
	}


	return commitSHA, nil
}

// RecoverODMWorkspace resumes a Git-committed workspace.
// It never executes Git Commit.
func RecoverODMWorkspace(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
) (string, error) {
	if doer == nil || doer.ID <= 0 {
		return "", fmt.Errorf("无效的当前用户")
	}

	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return "", err
	}

	workspace := new(odm_model.CommitWorkspace)

	has, err := db.GetEngine(ctx).
		Where(
			"product_id = ? AND product_version_id = ? AND owner_user_id = ?",
			productID,
			versionID,
			doer.ID,
		).
		In("status", ODMWorkspaceStatusCommitting, ODMWorkspaceStatusRecoveryRequired, ODMWorkspaceStatusCompleted).
		Get(workspace)
	if err != nil {
		return "", fmt.Errorf("读取异常工作区失败: %w", err)
	}
	if !has {
		return "", fmt.Errorf("没有需要恢复的工程变更")
	}

	// Legacy records without a proven workspace must never be absorbed into
	// this recovery attempt or left behind while reporting recovery as complete.
	unassignedCount, countErr := odm_model.CountUnassignedPendingBOMUpdateRecords(ctx, versionID)
	if countErr != nil {
		return "", fmt.Errorf("检查历史未归属BOM变更失败: %w", countErr)
	}
	if unassignedCount > 0 {
		return "", fmt.Errorf("发现%d条历史BOM变更未绑定Workspace，无法安全判断其是否属于当前恢复批次；记录已保留，未执行自动恢复", unassignedCount)
	}

	if workspace.Status == ODMWorkspaceStatusCompleted {
		return workspace.CommitSHA, nil
	}

	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return "", err
	}

	if product.RepoID != workspace.RepoID {
		return "", fmt.Errorf("工作区Repository不匹配")
	}

	repo, err := repo_model.GetRepositoryByID(ctx, workspace.RepoID)
	if err != nil {
		return "", err
	}

	commitSHA := strings.TrimSpace(workspace.CommitSHA)

	// 1. SHA已经持久化时，直接使用原SHA。
	// SHA缺失时，通过唯一工作区标识搜索Git历史。
	if commitSHA == "" {
		commitSHA, err = findWorkspaceCommitSHA(
			ctx,
			repo,
			workspace.BranchName,
			workspace.WorkspaceUUID,
		)
		if err != nil {
			return "", fmt.Errorf("识别Git提交失败: %w", err)
		}

		if commitSHA == "" {
			branch, branchErr := git_model.GetBranchExisting(
				ctx,
				repo.ID,
				workspace.BranchName,
			)
			if branchErr != nil {
				return "", branchErr
			}

			if branch.CommitID != workspace.BaseCommitID {
				return "", fmt.Errorf(
					"未找到工作区对应的Git提交，但Branch已变化；为防止重复Commit，保留现场并等待人工核查",
				)
			}

			// 原始HEAD没有变化且没有找到工作区标识，
			// 可以确认本次Git提交尚未进入该分支。
			bomChanges, err := odm_model.ListBOMUpdateRecords(
				ctx,
				versionID,
				odm_model.BOMUpdateCommitting,
			)
			if err != nil {
				return "", err
			}

			if err := ResetCommittingBOMChanges(ctx, bomChanges); err != nil {
				return "", fmt.Errorf("恢复BOM待提交状态失败: %w", err)
			}

			_, err = db.GetEngine(ctx).
				Where(
					"id = ? AND status IN (?, ?)",
					workspace.ID,
					ODMWorkspaceStatusCommitting,
					ODMWorkspaceStatusRecoveryRequired,
				).
				Cols("status", "commit_message").
				Update(&odm_model.CommitWorkspace{
					Status:        ODMWorkspaceStatusOpen,
					CommitMessage: "",
				})
			if err != nil {
				return "", fmt.Errorf("恢复工作区失败: %w", err)
			}

			return "", fmt.Errorf("Git尚未提交，工作区已恢复为待提交状态")
		}
	}

	// 2. 确认SHA属于当前产品版本分支。
	gitRepo, err := git_module.OpenRepository(ctx, repo)
	if err != nil {
		return "", err
	}

	isInBranch, branchErr := git_module.IsCommitInBranch(
		ctx,
		gitRepo,
		commitSHA,
		workspace.BranchName,
	)
	_ = gitRepo.Close()

	if branchErr != nil {
		return "", fmt.Errorf("验证Commit SHA失败: %w", branchErr)
	}
	if !isInBranch {
		return "", fmt.Errorf("Commit SHA不属于当前产品版本Branch，拒绝恢复")
	}

	// 3. 补齐SHA持久化。
	if err := persistWorkspaceCommitSHA(
		ctx,
		workspace,
		commitSHA,
	); err != nil {
		return commitSHA, fmt.Errorf("恢复Commit SHA持久化失败: %w", err)
	}

	// 4. 只应用数据库，不执行Git Commit。
	if err := ApplyCommittedBOMChanges(
		ctx,
		versionID,
		workspace.WorkspaceUUID,
		commitSHA,
	); err != nil {
		return commitSHA, fmt.Errorf("恢复BOM应用失败: %w", err)
	}

	// 5. 标记完成。
	affected, err := db.GetEngine(ctx).
		Where(
			"id = ? AND commit_sha = ? AND status = ?",
			workspace.ID,
			commitSHA,
			ODMWorkspaceStatusRecoveryRequired,
		).
		Cols("status").
		Update(&odm_model.CommitWorkspace{
			Status: ODMWorkspaceStatusCompleted,
		})
	if err != nil {
		return commitSHA, fmt.Errorf("恢复工作区完成状态失败: %w", err)
	}
	if affected == 0 {
		return commitSHA, fmt.Errorf("工作区状态已发生变化，请重新读取")
	}

	// 6. 清理临时文件。
	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return commitSHA, fmt.Errorf("工作区已完成，但读取临时文件清单失败: %w", err)
	}

	for _, change := range changes {
		if change.UploadUUID == "" {
			continue
		}
		if err := repo_model.DeleteUploadByUUID(ctx, change.UploadUUID); err != nil {
			log.Error(
				"恢复后清理临时文件失败 UUID=%s: %v",
				change.UploadUUID,
				err,
			)
		}
	}

	return commitSHA, nil
}

