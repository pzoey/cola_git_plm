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
	"uuid"

	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	issues_model "gitea.dev/models/issues"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	git_module "gitea.dev/modules/git"
	"gitea.dev/modules/log"
	issue_service "gitea.dev/services/issue"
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

// GetCommitWorkspaceChanges returns the workspace and its pending changes.
func GetCommitWorkspaceChanges(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
) (*odm_model.CommitWorkspace, []CommitWorkspaceChange, error) {
	workspace, err := GetOrCreateCommitWorkspace(
		ctx, doer, productID, versionID,
	)
	if err != nil {
		return nil, nil, err
	}

	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return nil, nil, err
	}

	return workspace, changes, nil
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

// CommitODMWorkspace submits all pending workspace changes
// as one Git commit.
func CommitODMWorkspace(
	ctx context.Context,
	doer *user_model.User,
	productID int64,
	versionID int64,
	title string,
	reason string,
	description string,
	issueIndex int64,
) (string, error) {
	title = strings.TrimSpace(title)
	reason = strings.TrimSpace(reason)
	description = strings.TrimSpace(description)

	if doer == nil || doer.ID <= 0 {
		return "", fmt.Errorf("无效的当前用户")
	}

	if title == "" {
		return "", fmt.Errorf("变更标题不能为空")
	}

	if reason == "" {
		return "", fmt.Errorf("变更原因不能为空")
	}

	// 1. Load workspace.
	workspace, err := GetCommitWorkspace(
		ctx, doer, productID, versionID,
	)
	if err != nil {
		return "", err
	}

	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return "", err
	}

	bomPending, err := odm_model.ListPendingBOMUpdateRecords(ctx, versionID)
	if err != nil {
		return "", err
	}

	if len(changes) == 0 && len(bomPending) == 0 {
		return "", fmt.Errorf("当前没有待提交的工程变更")
	}

	// 2. Load product and version.
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return "", err
	}

	version := new(odm_model.ProductVersion)

	has, err := db.GetEngine(ctx).
		Where("id = ? AND product_id = ?", versionID, productID).
		Get(version)
	if err != nil {
		return "", err
	}
	if !has {
		return "", fmt.Errorf("产品版本不存在")
	}

	if version.BranchName != workspace.BranchName {
		return "", fmt.Errorf("产品版本与工作区 Branch 不一致")
	}

	// 3. Load repository.
	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		return "", err
	}

	if repo.ID != workspace.RepoID {
		return "", fmt.Errorf("工作区 Repository 不匹配")
	}

	// Validate the selected issue belongs to this repository.
	var linkedIssue *issues_model.Issue

	if issueIndex > 0 {
		linkedIssue, err = issues_model.GetIssueByIndex(
			ctx,
			repo.ID,
			issueIndex,
		)
		if err != nil {
			return "", fmt.Errorf("关联工单不存在: %w", err)
		}

		if linkedIssue.IsPull {
			return "", fmt.Errorf("不能关联 Pull Request")
		}

		if linkedIssue.IsClosed {
			return "", fmt.Errorf("关联工单已经关闭")
		}
	}

	// 4. Check current branch HEAD.
	branch, err := git_model.GetBranchExisting(
		ctx,
		repo.ID,
		workspace.BranchName,
	)
	if err != nil {
		return "", err
	}

	if branch.ID != version.BranchID {
		return "", fmt.Errorf("产品版本 Branch 关联不一致")
	}

	if branch.CommitID != workspace.BaseCommitID {
		return "", fmt.Errorf(
			"Branch 已发生变化，请重新加载工作区后再提交",
		)
	}

	// 5. Build Git file operations.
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
				return "", fmt.Errorf(
					"文件缺少上传记录: %s",
					targetPath,
				)
			}

			upload, err := repo_model.GetUploadByUUID(
				ctx, change.UploadUUID,
			)
			if err != nil {
				return "", fmt.Errorf(
					"读取上传文件失败 %s: %w",
					targetPath,
					err,
				)
			}

			file, err := os.Open(upload.LocalPath())
			if err != nil {
				return "", fmt.Errorf(
					"打开上传文件失败 %s: %w",
					targetPath,
					err,
				)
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
			return "", fmt.Errorf(
				"不支持的文件操作: %s",
				change.Operation,
			)
		}
	}

	// 6. Build commit message.
	message := title +
		"\n\n变更原因：\n" + reason

	if description != "" {
		message += "\n\n变更说明：\n" + description
	}

	message += "\n\n产品版本：" + version.VersionCode

	if linkedIssue != nil {
		message += fmt.Sprintf(
			"\n\n关联工单：#%d %s",
			linkedIssue.Index,
			linkedIssue.Title,
		)
	}
	// 7. Lock workspace to prevent duplicate commits.
	affected, err := db.GetEngine(ctx).
		Where("id = ? AND owner_user_id = ? AND status = ?",
			workspace.ID, doer.ID, "open").
		Cols("status").
		Update(&odm_model.CommitWorkspace{
			Status: "committing",
		})
	if err != nil {
		return "", fmt.Errorf("锁定工作区失败: %w", err)
	}

	if affected == 0 {
		return "", fmt.Errorf("工作区已被提交或正在处理中")
	}

	bomChanges, err := LockPendingBOMChanges(ctx, versionID)
	if err != nil {
		_, _ = db.GetEngine(ctx).
			Where("id = ? AND status = ?", workspace.ID, "committing").
			Cols("status").
			Update(&odm_model.CommitWorkspace{Status: "open"})
		return "", err
	}

	committed := false

	defer func() {
		if !committed {
			_, _ = db.GetEngine(ctx).
				Where("id = ? AND status = ?", workspace.ID, "committing").
				Cols("status").
				Update(&odm_model.CommitWorkspace{Status: "open"})

			if err := ResetCommittingBOMChanges(ctx, bomChanges); err != nil {
				log.Error("恢复BOM待提交状态失败: %v", err)
			}
		}
	}()

	// 8. Execute one native Gitea commit.
	_, err = files_service.ChangeRepoFiles(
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
	if err != nil {
		return "", fmt.Errorf("Git Commit 失败: %w", err)
	}

	committed = true

	// 9. Read the new branch HEAD.
	branch, err = git_model.GetBranchExisting(
		ctx,
		repo.ID,
		workspace.BranchName,
	)
	if err != nil {
		return "", fmt.Errorf(
			"Commit 已成功，但读取新 Commit SHA 失败: %w",
			err,
		)
	}

	commitSHA := branch.CommitID

	// Git Commit 成功后，才正式应用 BOM 变更。
	if err := ApplyCommittedBOMChanges(
		ctx,
		versionID,
		commitSHA,
	); err != nil {
		return commitSHA, fmt.Errorf(
			"Git Commit 已成功，但BOM生效失败，Commit SHA=%s: %w",
			commitSHA,
			err,
		)
	}

	// 10. Remove workspace and temporary uploads.
	if _, err := db.GetEngine(ctx).
		ID(workspace.ID).
		Delete(new(odm_model.CommitWorkspace)); err != nil {
		return commitSHA, fmt.Errorf(
			"Commit 已成功，但清理工作区失败: %w",
			err,
		)
	}

	for _, change := range changes {
		if change.UploadUUID == "" {
			continue
		}

		if err := repo_model.DeleteUploadByUUID(
			ctx, change.UploadUUID,
		); err != nil {
			// Git commit has already succeeded.
			// Do not report this as a failed commit.
			continue
		}
	}

	// Close the linked issue only after Git commit succeeds.
	if linkedIssue != nil {
		if err := issue_service.CloseIssue(
			ctx,
			linkedIssue,
			doer,
			commitSHA,
		); err != nil {
			return commitSHA, fmt.Errorf(
				"Git Commit 已成功，但工单 #%d 自动关闭失败: %w",
				linkedIssue.Index,
				err,
			)
		}
	}

	return commitSHA, nil
}

// ListOpenCommitIssues returns open, non-pull-request issues
// belonging to the product repository.
func ListOpenCommitIssues(
	ctx context.Context,
	productID int64,
) (issues_model.IssueList, error) {
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		return nil, err
	}

	issues := make(issues_model.IssueList, 0)

	err = db.GetEngine(ctx).
		Where("repo_id = ?", product.RepoID).
		And("is_closed = ?", false).
		And("is_pull = ?", false).
		OrderBy("`index` DESC").
		Limit(200).
		Find(&issues)
	if err != nil {
		return nil, fmt.Errorf("读取产品未关闭工单失败: %w", err)
	}

	return issues, nil
}
