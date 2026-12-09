// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"os"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	git_module "gitea.dev/modules/git"
	"gitea.dev/modules/log"
	repo_module "gitea.dev/modules/repository"
	"gitea.dev/modules/setting"
	files_service "gitea.dev/services/repository/files"
)

// freezeWorkspace persists intent and the version activity slot BEFORE Git is
// called. The revision and exact BOM batch are frozen in this one transaction.
func freezeWorkspace(ctx context.Context, doer *user_model.User, productID, versionID int64, expected WorkspaceExpectation, targetStatus, message string) (*odm_model.CommitWorkspace, error) {
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return nil, err
	}
	var workspace *odm_model.CommitWorkspace
	err := odm_model.WithProductVersionCoordination(ctx, versionID, func(txCtx context.Context, version *odm_model.ProductVersion) error {
		var err error
		workspace, err = getExpectedWorkspace(txCtx, doer, productID, versionID, expected)
		if err != nil {
			return err
		}
		if workspace.Status == ODMWorkspaceStatusCompleted && targetStatus == ODMWorkspaceStatusCommitting && workspace.CommitSHA != "" && workspace.FrozenRevision == expected.Revision {
			return nil
		}
		if workspace.Status != ODMWorkspaceStatusOpen {
			return odm_model.ErrWorkspaceConflict
		}
		if version.ProductID != productID {
			return fmt.Errorf("产品版本不属于当前产品")
		}
		if err = odm_model.AcquireWorkspaceActivity(txCtx, versionID, workspace.ID); err != nil {
			return err
		}
		changes, err := loadWorkspaceChanges(workspace)
		if err != nil {
			return err
		}
		bom, err := odm_model.ListPendingBOMUpdateRecords(txCtx, versionID, workspace.WorkspaceUUID)
		if err != nil {
			return err
		}
		drafts, err := WorkspaceMaterialDrafts(workspace)
		if err != nil {
			return err
		}
		if err := validateWorkspaceMaterials(txCtx, workspace); err != nil {
			return err
		}
		if len(changes) == 0 && len(bom) == 0 && len(drafts) == 0 {
			return fmt.Errorf("当前没有待提交的工程变更")
		}
		if err = ValidatePendingBOMChanges(txCtx, versionID, workspace.WorkspaceUUID); err != nil {
			return err
		}
		if err = ensureWorkspaceUploadDigests(txCtx, workspace); err != nil {
			return err
		}
		hash, err := workspaceContentHash(txCtx, workspace)
		if err != nil {
			return err
		}
		if workspace.ContentHash != "" && workspace.ContentHash != hash {
			return fmt.Errorf("工作区实际内容与修订摘要不一致，拒绝冻结")
		}
		workspace.FrozenRevision = workspace.WorkspaceRevision
		workspace.FrozenContentHash = hash
		workspace.ContentHash = hash
		workspace.Status = targetStatus
		workspace.CommitMessage = message
		if message != "" {
			workspace.CommitMessage += fmt.Sprintf("\n\n%s\nODM-Revision: %d\nODM-Content: %s", workspaceCommitMarker(workspace.WorkspaceUUID), workspace.FrozenRevision, hash)
		}
		affected, err := db.GetEngine(txCtx).Where("id = ? AND workspace_revision = ? AND status = ?", workspace.ID, expected.Revision, ODMWorkspaceStatusOpen).
			Cols("status", "content_hash", "frozen_revision", "frozen_content_hash", "commit_message").Update(workspace)
		if err != nil {
			return err
		}
		if affected != 1 {
			return odm_model.ErrWorkspaceConflict
		}
		if targetStatus == ODMWorkspaceStatusCommitting {
			_, err = LockPendingBOMChanges(txCtx, versionID, workspace.WorkspaceUUID)
		}
		return err
	})
	return workspace, err
}

// FreezeWorkspaceForApproval is the W09 concurrency primitive for W20. W20 must
// call it in the same transaction as its approval snapshot/round creation, and
// use the same version coordinator for rejection/withdrawal. No new approval
// endpoint or approval authority is introduced by W09.
func FreezeWorkspaceForApproval(ctx context.Context, doer *user_model.User, productID, versionID int64, expected WorkspaceExpectation) (*odm_model.CommitWorkspace, error) {
	return freezeWorkspace(ctx, doer, productID, versionID, expected, "pending_approval", "")
}

func persistWorkspaceCommitSHA(ctx context.Context, workspace *odm_model.CommitWorkspace, commitSHA string) error {
	if commitSHA == "" {
		return fmt.Errorf("Commit SHA不能为空")
	}
	return db.WithTx(ctx, func(txCtx context.Context) error {
		// CAS the workspace first; a different revision/state cannot write BOM SHA.
		affected, err := db.GetEngine(txCtx).
			Where("id = ? AND workspace_revision = ? AND frozen_revision = ? AND frozen_content_hash = ?", workspace.ID, workspace.WorkspaceRevision, workspace.FrozenRevision, workspace.FrozenContentHash).
			And("status IN (?, ?)", ODMWorkspaceStatusCommitting, ODMWorkspaceStatusRecoveryRequired).
			And("(commit_sha = '' OR commit_sha IS NULL OR commit_sha = ?)", commitSHA).
			Cols("commit_sha", "status").Update(&odm_model.CommitWorkspace{CommitSHA: commitSHA, Status: ODMWorkspaceStatusRecoveryRequired})
		if err != nil {
			return err
		}
		if affected != 1 {
			// MySQL may report zero for an idempotent same-SHA update.
			current := new(odm_model.CommitWorkspace)
			has, err := db.GetEngine(txCtx).ID(workspace.ID).Get(current)
			if err != nil {
				return err
			}
			if !has || current.WorkspaceRevision != workspace.WorkspaceRevision || current.FrozenRevision != workspace.FrozenRevision || current.FrozenContentHash != workspace.FrozenContentHash || current.Status != ODMWorkspaceStatusRecoveryRequired || current.CommitSHA != commitSHA {
				return odm_model.ErrWorkspaceConflict
			}
		}
		return odm_model.PersistCommittingBOMCommitSHA(txCtx, workspace.ProductVersionID, workspace.WorkspaceUUID, commitSHA)
	})
}

// resetFrozenWorkspace is used only after positively confirming that no Git
// commit entered the branch. Slot release, BOM reset and the new revision are
// atomic. Bumping revision fences every request from before the failed attempt.
func resetFrozenWorkspace(ctx context.Context, workspace *odm_model.CommitWorkspace) error {
	if !db.InTransaction(ctx) {
		return fmt.Errorf("恢复待编辑状态必须在版本协调事务中执行")
	}
	records := make([]*odm_model.BOMUpdateRecord, 0)
	if err := db.GetEngine(ctx).Where("product_version_id = ? AND workspace_uuid = ? AND update_status = ?", workspace.ProductVersionID, workspace.WorkspaceUUID, odm_model.BOMUpdateCommitting).Find(&records); err != nil {
		return err
	}
	if err := ResetCommittingBOMChanges(ctx, records); err != nil {
		return err
	}
	affected, err := db.GetEngine(ctx).
		Where("id = ? AND workspace_revision = ? AND frozen_revision = ?", workspace.ID, workspace.WorkspaceRevision, workspace.FrozenRevision).
		And("(frozen_content_hash = ? OR (frozen_content_hash IS NULL AND ? = ''))", workspace.FrozenContentHash, workspace.FrozenContentHash).
		And("status IN (?, ?) AND (commit_sha = '' OR commit_sha IS NULL)", ODMWorkspaceStatusCommitting, ODMWorkspaceStatusRecoveryRequired).
		Cols("status", "workspace_revision", "commit_message", "frozen_revision", "frozen_content_hash").
		Update(&odm_model.CommitWorkspace{Status: ODMWorkspaceStatusOpen, WorkspaceRevision: workspace.WorkspaceRevision + 1})
	if err != nil {
		return err
	}
	if affected != 1 {
		return odm_model.ErrWorkspaceConflict
	}
	return odm_model.ReleaseWorkspaceActivity(ctx, workspace.ProductVersionID, workspace.ID)
}

func completeFrozenWorkspace(ctx context.Context, workspace *odm_model.CommitWorkspace, commitSHA string) error {
	affected, err := db.GetEngine(ctx).
		Where("id = ? AND workspace_revision = ? AND frozen_revision = ? AND frozen_content_hash = ? AND status = ? AND commit_sha = ?", workspace.ID, workspace.WorkspaceRevision, workspace.FrozenRevision, workspace.FrozenContentHash, ODMWorkspaceStatusRecoveryRequired, commitSHA).
		Cols("status").Update(&odm_model.CommitWorkspace{Status: ODMWorkspaceStatusCompleted})
	if err != nil {
		return err
	}
	if affected != 1 {
		return odm_model.ErrWorkspaceConflict
	}
	return odm_model.ReleaseWorkspaceActivity(ctx, workspace.ProductVersionID, workspace.ID)
}

// workspaceRepository verifies the actual engineering mapping and HEAD.
func workspaceRepository(ctx context.Context, workspace *odm_model.CommitWorkspace, version *odm_model.ProductVersion) (*repo_model.Repository, error) {
	product, err := odm_model.GetProductByID(ctx, workspace.ProductID)
	if err != nil {
		return nil, err
	}
	if !product.HasRepository() || !version.HasBranch() ||
		product.RepoID != workspace.RepoID || version.ProductID != workspace.ProductID || version.BranchName != workspace.BranchName {
		return nil, fmt.Errorf("工作区工程目标与产品版本不一致")
	}
	return repo_model.GetRepositoryByID(ctx, workspace.RepoID)
}

func workspaceBranchHead(ctx context.Context, repo *repo_model.Repository, branch string) (string, error) {
	gitRepo, err := git_module.OpenRepository(ctx, repo)
	if err != nil {
		return "", err
	}
	defer gitRepo.Close()
	commit, err := gitRepo.GetBranchCommit(ctx, branch)
	if err != nil {
		return "", err
	}
	return commit.ID.String(), nil
}

func createWorkspaceGitCommit(ctx context.Context, doer *user_model.User, workspace *odm_model.CommitWorkspace, repo *repo_model.Repository) (string, error) {
	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return "", err
	}
	files := make([]*files_service.ChangeRepoFile, 0, len(changes))
	opened := make([]*os.File, 0, len(changes))
	defer func() {
		for _, file := range opened {
			_ = file.Close()
		}
	}()
	seen := make(map[string]bool)
	for _, change := range changes {
		target, err := normalizeWorkspacePath(change.Path)
		if err != nil {
			return "", err
		}
		if seen[target] {
			return "", fmt.Errorf("重复文件路径: %s", target)
		}
		seen[target] = true
		switch change.Operation {
		case "create", "update":
			upload, err := repo_model.GetUploadByUUID(ctx, change.UploadUUID)
			if err != nil {
				return "", err
			}
			file, err := os.Open(upload.LocalPath())
			if err != nil {
				return "", err
			}
			opened = append(opened, file)
			files = append(files, &files_service.ChangeRepoFile{Operation: "upload", TreePath: target, SHA: change.BaseBlobSHA, ContentReader: file})
		case "delete":
			files = append(files, &files_service.ChangeRepoFile{Operation: "delete", TreePath: target, SHA: change.BaseBlobSHA})
		default:
			return "", fmt.Errorf("不支持的文件操作: %s", change.Operation)
		}
	}
	ctx = repo_module.ContextWithOfficialGitWrite(ctx)
	result, err := files_service.ChangeRepoFiles(ctx, repo, doer, &files_service.ChangeRepoFilesOptions{
		LastCommitID: workspace.BaseCommitID, OldBranch: workspace.BranchName, NewBranch: workspace.BranchName,
		Message: workspace.CommitMessage, Files: files, ForcePush: false,
	})
	if err != nil {
		return "", err
	}
	if result == nil || result.Commit == nil || result.Commit.SHA == "" {
		return "", fmt.Errorf("Git未返回有效Commit SHA")
	}
	return result.Commit.SHA, nil
}

func CommitODMWorkspace(ctx context.Context, doer *user_model.User, productID, versionID int64, title, changeType, reason, description string, expected WorkspaceExpectation) (string, error) {
	if db.InTransaction(ctx) {
		return "", fmt.Errorf("正式提交必须从独立请求上下文启动，以便先持久化提交意图")
	}
	title, changeType, reason, description = strings.TrimSpace(title), strings.TrimSpace(changeType), strings.TrimSpace(reason), strings.TrimSpace(description)
	if title == "" || reason == "" || !IsValidODMChangeType(changeType) {
		return "", fmt.Errorf("变更标题、有效变更类型和原因不能为空")
	}
	message := title + "\n\n变更类型：" + changeType + "\n\n变更原因：\n" + reason
	if description != "" {
		message += "\n\n变更说明：\n" + description
	}
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil {
		return "", err
	}
	message += "\n\n产品版本：" + version.VersionCode
	workspace, err := freezeWorkspace(ctx, doer, productID, versionID, expected, ODMWorkspaceStatusCommitting, message)
	if err != nil {
		return "", err
	}
	if workspace.Status == ODMWorkspaceStatusCompleted {
		return workspace.CommitSHA, nil
	}
	return executeFrozenWorkspace(ctx, doer, productID, versionID, expected, false)
}

// ReprepareODMWorkspaceBase explicitly moves an editable draft onto the
// current branch HEAD. It preserves every staged file and BOM record, and
// changes only the baseline, content digest, and optimistic revision.
func ReprepareODMWorkspaceBase(ctx context.Context, doer *user_model.User, productID, versionID int64, expected WorkspaceExpectation) (string, error) {
	if expected.ID <= 0 || strings.TrimSpace(expected.UUID) == "" {
		return "", fmt.Errorf("重新准备必须明确指定Workspace ID和UUID")
	}
	if db.InTransaction(ctx) {
		return "", fmt.Errorf("重新准备基线必须从独立请求上下文启动")
	}
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return "", err
	}
	var newBase string
	err := odm_model.WithProductVersionCoordination(ctx, versionID, func(txCtx context.Context, version *odm_model.ProductVersion) error {
		workspace, err := getExpectedWorkspace(txCtx, doer, productID, versionID, expected)
		if err != nil {
			return err
		}
		if version.ProductID != productID || version.ActiveReleaseID != 0 || version.ActiveWorkspaceID != 0 {
			return fmt.Errorf("产品版本存在其他活动批次，不能重新准备基线")
		}
		if workspace.Status != ODMWorkspaceStatusOpen || workspace.CommitSHA != "" {
			return fmt.Errorf("只有未提交的开放工作区可以重新准备基线")
		}
		if workspace.WorkspaceRevision == int64(1<<63-1) {
			return fmt.Errorf("工作区修订号已达到上限")
		}
		repo, err := workspaceRepository(txCtx, workspace, version)
		if err != nil {
			return err
		}
		newBase, err = workspaceBranchHead(txCtx, repo, workspace.BranchName)
		if err != nil {
			return err
		}
		if newBase == workspace.BaseCommitID {
			return nil
		}
		// Preserve the original file operations and BOM batch. Their original
		// blob/before values remain intact so later Git/BOM validation can detect
		// conflicts instead of silently overwriting concurrent work.
		oldBase := workspace.BaseCommitID
		workspace.BaseCommitID = newBase
		newHash, err := workspaceContentHash(txCtx, workspace)
		if err != nil {
			return err
		}
		affected, err := db.GetEngine(txCtx).
			Where("id = ? AND workspace_revision = ? AND status = ? AND base_commit_id = ?", workspace.ID, expected.Revision, ODMWorkspaceStatusOpen, oldBase).
			Cols("base_commit_id", "content_hash", "workspace_revision").
			Update(&odm_model.CommitWorkspace{BaseCommitID: newBase, ContentHash: newHash, WorkspaceRevision: expected.Revision + 1})
		if err != nil {
			return err
		}
		if affected != 1 {
			return odm_model.ErrWorkspaceConflict
		}
		return nil
	})
	return newBase, err
}

// RecoverODMWorkspace coordinates the exact original UUID/revision. It NEVER
// invokes ChangeRepoFiles. Broader W10 rebase/manual resolution remains separate.
func RecoverODMWorkspace(ctx context.Context, doer *user_model.User, productID, versionID int64, expected WorkspaceExpectation) (string, error) {
	if expected.ID <= 0 || strings.TrimSpace(expected.UUID) == "" {
		return "", fmt.Errorf("恢复必须明确指定Workspace ID和UUID")
	}
	return executeFrozenWorkspace(ctx, doer, productID, versionID, expected, true)
}

func executeFrozenWorkspace(ctx context.Context, doer *user_model.User, productID, versionID int64, expected WorkspaceExpectation, recovery bool) (string, error) {
	if db.InTransaction(ctx) {
		return "", fmt.Errorf("Git执行与恢复必须从独立请求上下文启动")
	}
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return "", err
	}
	var commitSHA string
	var operationErr error
	var cleanup *odm_model.CommitWorkspace
	// txCtx owns ONLY the version row while Git and SHA/BOM durable writes use
	// ctx (separate, committed transactions) on row-lock databases. SQLite uses
	// one transaction because it serializes every writer; on rollback its original
	// durable intent and Git UUID marker are the recovery credentials.
	err := odm_model.WithProductVersionCoordination(ctx, versionID, func(txCtx context.Context, version *odm_model.ProductVersion) error {
		workCtx := ctx
		if setting.Database.Type.IsSQLite3() {
			workCtx = txCtx
		}
		workspace, err := getExpectedWorkspace(workCtx, doer, productID, versionID, expected)
		if err != nil {
			return err
		}
		if workspace.Status == ODMWorkspaceStatusCompleted && workspace.CommitSHA != "" {
			commitSHA = workspace.CommitSHA
			if version.ActiveWorkspaceID == workspace.ID {
				return odm_model.ReleaseWorkspaceActivity(txCtx, versionID, workspace.ID)
			}
			return nil
		}
		if version.ActiveReleaseID != 0 || version.ActiveWorkspaceID != workspace.ID {
			return fmt.Errorf("工作区与产品版本活动批次不一致，拒绝执行")
		}
		if workspace.Status != ODMWorkspaceStatusCommitting && workspace.Status != ODMWorkspaceStatusRecoveryRequired {
			return odm_model.ErrWorkspaceConflict
		}
		if !recovery && workspace.Status != ODMWorkspaceStatusCommitting {
			return fmt.Errorf("提交已进入恢复阶段，请使用恢复入口")
		}
		if err = ensureNoUnassignedPendingBOMChanges(workCtx, versionID); err != nil {
			return err
		}
		repo, err := workspaceRepository(workCtx, workspace, version)
		if err != nil {
			return err
		}
		commitSHA = strings.TrimSpace(workspace.CommitSHA)
		if commitSHA == "" {
			commitSHA, err = findWorkspaceCommitSHA(workCtx, repo, workspace.BranchName, workspace.WorkspaceUUID)
			if err != nil {
				return err
			}
		}
		if recovery && commitSHA == "" {
			head, err := workspaceBranchHead(workCtx, repo, workspace.BranchName)
			if err != nil {
				return err
			}
			if head != workspace.BaseCommitID {
				return fmt.Errorf("未找到原Commit且HEAD已变化，保留活动批次，等待W10明确核查")
			}
			if err = resetFrozenWorkspace(txCtx, workspace); err != nil {
				return err
			}
			operationErr = fmt.Errorf("已确认Git未提交，原工作区已恢复可编辑，活动批次已释放")
			return nil
		}
		hash, err := workspaceContentHash(workCtx, workspace)
		if err != nil {
			return err
		}
		if workspace.FrozenContentHash == "" && recovery {
			// Legacy committing rows adopted by migration 382 have no hash. Adopt
			// once, under the version lock, without changing their status/content.
			affected, err := db.GetEngine(workCtx).Where("id = ? AND workspace_revision = ? AND (frozen_content_hash = '' OR frozen_content_hash IS NULL)", workspace.ID, expected.Revision).
				And("status IN (?, ?)", ODMWorkspaceStatusCommitting, ODMWorkspaceStatusRecoveryRequired).
				Cols("content_hash", "frozen_content_hash", "frozen_revision").Update(&odm_model.CommitWorkspace{ContentHash: hash, FrozenContentHash: hash, FrozenRevision: workspace.WorkspaceRevision})
			if err != nil {
				return err
			}
			if affected != 1 {
				return odm_model.ErrWorkspaceConflict
			}
			workspace.FrozenRevision, workspace.FrozenContentHash = workspace.WorkspaceRevision, hash
		}
		if workspace.FrozenRevision != workspace.WorkspaceRevision || workspace.FrozenContentHash != hash {
			return fmt.Errorf("冻结修订或原BOM批次内容不一致，拒绝执行")
		}
		if commitSHA == "" && !recovery {
			if err = validateWorkspaceUploads(workCtx, workspace); err != nil {
				if resetErr := resetFrozenWorkspace(txCtx, workspace); resetErr != nil {
					return resetErr
				}
				operationErr = fmt.Errorf("本次尚未执行Git，活动批次已释放: %w", err)
				return nil
			}
			head, err := workspaceBranchHead(workCtx, repo, workspace.BranchName)
			if err != nil {
				return err
			}
			if head != workspace.BaseCommitID {
				if err = resetFrozenWorkspace(txCtx, workspace); err != nil {
					return err
				}
				operationErr = fmt.Errorf("工程基线已变化，本次尚未执行Git，活动批次已释放；请重新准备基线（W10）")
				return nil
			}
			commitSHA, operationErr = createWorkspaceGitCommit(workCtx, doer, workspace, repo)
			if commitSHA == "" {
				commitSHA, err = findWorkspaceCommitSHA(workCtx, repo, workspace.BranchName, workspace.WorkspaceUUID)
				if err != nil {
					return fmt.Errorf("Git结果无法确认，请恢复原工作区: %w", err)
				}
			}
		}
		if commitSHA == "" {
			head, err := workspaceBranchHead(workCtx, repo, workspace.BranchName)
			if err != nil {
				return err
			}
			if head != workspace.BaseCommitID {
				return fmt.Errorf("未找到原Commit且HEAD已变化，保留活动批次，等待W10明确核查")
			}
			if err = resetFrozenWorkspace(txCtx, workspace); err != nil {
				return err
			}
			if operationErr == nil {
				operationErr = fmt.Errorf("已确认Git未提交，原工作区已恢复可编辑，活动批次已释放")
			}
			return nil
		}
		gitRepo, err := git_module.OpenRepository(workCtx, repo)
		if err != nil {
			return err
		}
		originalCommit, readErr := gitRepo.GetCommit(workCtx, commitSHA)
		if readErr != nil {
			_ = gitRepo.Close()
			return readErr
		}
		originalMessage := originalCommit.MessageUTF8()
		if !strings.Contains(originalMessage, workspaceCommitMarker(workspace.WorkspaceUUID)) {
			_ = gitRepo.Close()
			return fmt.Errorf("Commit与原工作区UUID不一致")
		}
		if strings.Contains(workspace.CommitMessage, "ODM-Content: ") &&
			(!strings.Contains(originalMessage, fmt.Sprintf("ODM-Revision: %d\n", workspace.FrozenRevision)) || !strings.Contains(originalMessage, "ODM-Content: "+workspace.FrozenContentHash)) {
			_ = gitRepo.Close()
			return fmt.Errorf("Commit与冻结修订及BOM批次摘要不一致")
		}
		inBranch, checkErr := git_module.IsCommitInBranch(workCtx, gitRepo, commitSHA, workspace.BranchName)
		_ = gitRepo.Close()
		if checkErr != nil {
			return checkErr
		}
		if !inBranch {
			return fmt.Errorf("原Commit不属于工作区目标版本，拒绝应用BOM")
		}
		if err = persistWorkspaceCommitSHA(workCtx, workspace, commitSHA); err != nil {
			return fmt.Errorf("Git已成功，保存原SHA失败，请恢复: %w", err)
		}
		if err = applyWorkspaceMaterials(workCtx, workspace); err != nil {
			return fmt.Errorf("Git已成功，物料建档应用失败，请恢复原工作区: %w", err)
		}
		if err = ApplyCommittedBOMChanges(workCtx, versionID, workspace.WorkspaceUUID, commitSHA); err != nil {
			return fmt.Errorf("Git已成功，原BOM批次应用失败，请恢复: %w", err)
		}
		if err = completeFrozenWorkspace(txCtx, workspace, commitSHA); err != nil {
			return err
		}
		operationErr = nil
		cleanup = workspace
		return nil
	})
	if err != nil {
		return commitSHA, err
	}
	if operationErr != nil {
		return commitSHA, operationErr
	}
	if cleanup != nil {
		changes, err := loadWorkspaceChanges(cleanup)
		if err != nil {
			log.Error("读取已完成工作区清理清单失败: %v", err)
		}
		for _, change := range changes {
			if change.UploadUUID != "" {
				if err := repo_model.DeleteUploadByUUID(ctx, change.UploadUUID); err != nil {
					log.Error("清理已完成工作区上传失败: %v", err)
				}
			}
		}
	}
	return commitSHA, nil
}
