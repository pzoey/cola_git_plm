// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
)

// WorkspaceExpectation is supplied by the page that read the workspace. Never
// infer it from the current user's newest/open workspace during a write request.
type WorkspaceExpectation struct {
	ID       int64
	UUID     string
	Revision int64
}

func getExpectedWorkspace(ctx context.Context, doer *user_model.User, productID, versionID int64, expected WorkspaceExpectation) (*odm_model.CommitWorkspace, error) {
	if doer == nil || doer.ID <= 0 || strings.TrimSpace(expected.UUID) == "" || expected.Revision < 0 {
		return nil, fmt.Errorf("缺少有效工作区UUID或预期修订号，请刷新页面")
	}
	workspace := new(odm_model.CommitWorkspace)
	query := db.GetEngine(ctx).Where("workspace_uuid = ? AND product_id = ? AND product_version_id = ? AND owner_user_id = ?", expected.UUID, productID, versionID, doer.ID)
	if expected.ID > 0 {
		query = query.And("id = ?", expected.ID)
	}
	has, err := query.Get(workspace)
	if err != nil {
		return nil, err
	}
	if !has || workspace.WorkspaceRevision != expected.Revision {
		return nil, odm_model.ErrWorkspaceConflict
	}
	return workspace, nil
}

func GetOrCreateCommitWorkspace(ctx context.Context, doer *user_model.User, productID, versionID int64) (*odm_model.CommitWorkspace, error) {
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return nil, err
	}
	var workspace *odm_model.CommitWorkspace
	err := odm_model.WithProductVersionCoordination(ctx, versionID, func(txCtx context.Context, version *odm_model.ProductVersion) error {
		if version.ProductID != productID {
			return fmt.Errorf("产品版本不属于当前产品")
		}
		// Do not silently choose from preexisting duplicate legacy drafts.
		count, err := db.GetEngine(txCtx).Where("product_version_id = ? AND owner_user_id = ? AND status = ?", versionID, doer.ID, ODMWorkspaceStatusOpen).Count(new(odm_model.CommitWorkspace))
		if err != nil {
			return err
		}
		if count > 1 {
			return fmt.Errorf("存在多个历史草稿工作区，请明确处理批次，系统不会自动合并")
		}
		workspace, err = getOrCreateCommitWorkspace(txCtx, doer, productID, versionID)
		return err
	})
	return workspace, err
}

type workspaceBOMContent struct {
	ID         int64
	BOMID      int64
	Operation  string
	BeforeData string
	AfterData  string
}

// workspaceContentHash includes immutable file bytes, exact BOM record IDs and
// values, and the engineering target. Lifecycle/SHA changes do not alter content.
func workspaceContentHash(ctx context.Context, workspace *odm_model.CommitWorkspace) (string, error) {
	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return "", err
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	type fileContent struct {
		CommitWorkspaceChange
		SHA256 string
	}
	files := make([]fileContent, 0, len(changes))
	for _, change := range changes {
		item := fileContent{CommitWorkspaceChange: change}
		if change.UploadUUID != "" {
			item.SHA256 = change.ContentSHA256
			if item.SHA256 == "" {
				// Legacy drafts are initialized at their first edit/freeze.
				item.SHA256, err = workspaceUploadSHA256(ctx, change.UploadUUID)
				if err != nil {
					return "", err
				}
			}
		}
		files = append(files, item)
	}
	records := make([]*odm_model.BOMUpdateRecord, 0)
	err = db.GetEngine(ctx).Where("product_version_id = ? AND workspace_uuid = ?", workspace.ProductVersionID, workspace.WorkspaceUUID).
		In("update_status", odm_model.BOMUpdatePending, odm_model.BOMUpdateCommitting, odm_model.BOMUpdateCommitted).Asc("id").Find(&records)
	if err != nil {
		return "", err
	}
	bom := make([]workspaceBOMContent, 0, len(records))
	for _, record := range records {
		bom = append(bom, workspaceBOMContent{record.ID, record.BOMID, record.Operation, record.BeforeData, record.AfterData})
	}
	data, err := json.Marshal(struct {
		UUID                         string
		ProductID, VersionID, RepoID int64
		Branch, Base                 string
		Files                        []fileContent
		BOM                          []workspaceBOMContent
		Materials                    string `json:",omitempty"`
		TaskID                       int64  `json:",omitempty"`
		TaskTitle                    string `json:",omitempty"`
	}{workspace.WorkspaceUUID, workspace.ProductID, workspace.ProductVersionID, workspace.RepoID, workspace.BranchName, workspace.BaseCommitID, files, bom, workspaceMaterialHashContent(workspace), workspace.TaskID, workspace.TaskTitle})
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:]), nil
}

var errWorkspaceUnchanged = errors.New("workspace content unchanged")

// withWorkspaceEdit reserves revision BEFORE performing any content writes.
// Failed validation and effective no-ops roll back the reservation and all writes.
func withWorkspaceEdit(ctx context.Context, doer *user_model.User, productID, versionID int64, expected WorkspaceExpectation, edit func(context.Context, *odm_model.CommitWorkspace) error) error {
	if db.InTransaction(ctx) {
		return fmt.Errorf("暂存变更必须从独立请求上下文启动，以保证提交后清理文件")
	}
	if err := EnsureUserCanWriteProductVersion(ctx, doer, productID, versionID); err != nil {
		return err
	}
	var before, after []CommitWorkspaceChange
	err := odm_model.WithProductVersionCoordination(ctx, versionID, func(txCtx context.Context, version *odm_model.ProductVersion) error {
		if version.ProductID != productID || version.ActiveReleaseID != 0 {
			return fmt.Errorf("版本不匹配或已有发版任务进行中，暂不能修改")
		}
		workspace, err := getExpectedWorkspace(txCtx, doer, productID, versionID, expected)
		if err != nil {
			return err
		}
		if err = odm_model.CASWorkspaceEdit(txCtx, workspace.ID, expected.Revision); err != nil {
			return err
		}
		workspace.WorkspaceRevision++
		before, err = loadWorkspaceChanges(workspace)
		if err != nil {
			return err
		}
		beforeHash, err := workspaceContentHash(txCtx, workspace)
		if err != nil {
			return err
		}
		if err = edit(txCtx, workspace); err != nil {
			return err
		}
		if err = ensureWorkspaceUploadDigests(txCtx, workspace); err != nil {
			return err
		}
		after, err = loadWorkspaceChanges(workspace)
		if err != nil {
			return err
		}
		hash, err := workspaceContentHash(txCtx, workspace)
		if err != nil {
			return err
		}
		if hash == beforeHash && workspace.Status == ODMWorkspaceStatusOpen {
			return errWorkspaceUnchanged
		}
		affected, err := db.GetEngine(txCtx).Where("id = ? AND workspace_revision = ? AND status = ?", workspace.ID, workspace.WorkspaceRevision, ODMWorkspaceStatusOpen).
			Cols("content_hash", "status").Update(&odm_model.CommitWorkspace{ContentHash: hash, Status: workspace.Status})
		if err != nil {
			return err
		}
		if affected != 1 {
			return odm_model.ErrWorkspaceConflict
		}
		return nil
	})
	if errors.Is(err, errWorkspaceUnchanged) {
		return nil
	}
	if err != nil {
		return err
	}
	// External file deletion must happen only after the content transaction commits.
	keep := make(map[string]bool)
	for _, change := range after {
		keep[change.UploadUUID] = true
	}
	for _, change := range before {
		if change.UploadUUID != "" && !keep[change.UploadUUID] {
			if err := repo_model.DeleteUploadByUUID(ctx, change.UploadUUID); err != nil {
				log.Error("清理旧工作区上传失败: %v", err)
			}
		}
	}
	return nil
}

type WorkspaceUploadInput struct {
	Upload    *repo_model.Upload
	Path      string
	Operation string
	Size      int64
}

// RegisterWorkspaceUploads applies one multi-file request as one content revision.
func RegisterWorkspaceUploads(ctx context.Context, doer *user_model.User, productID, versionID int64, uploads []WorkspaceUploadInput, expected WorkspaceExpectation) error {
	if len(uploads) == 0 {
		return fmt.Errorf("请选择工程资料")
	}
	return withWorkspaceEdit(ctx, doer, productID, versionID, expected, func(txCtx context.Context, workspace *odm_model.CommitWorkspace) error {
		seen := make(map[string]bool)
		for _, item := range uploads {
			targetPath, err := normalizeWorkspacePath(item.Path)
			if err != nil {
				return err
			}
			if seen[targetPath] {
				return fmt.Errorf("重复文件路径: %s", targetPath)
			}
			seen[targetPath] = true
			if err := registerWorkspaceUpload(txCtx, workspace, item.Upload, targetPath, item.Operation, item.Size); err != nil {
				return err
			}
		}
		return nil
	})
}

func RegisterWorkspaceDelete(ctx context.Context, doer *user_model.User, productID, versionID int64, filePath string, expected WorkspaceExpectation) error {
	return withWorkspaceEdit(ctx, doer, productID, versionID, expected, func(txCtx context.Context, workspace *odm_model.CommitWorkspace) error {
		return registerWorkspaceDelete(txCtx, workspace, filePath)
	})
}

func RemoveWorkspaceChange(ctx context.Context, doer *user_model.User, productID, versionID int64, filePath string, expected WorkspaceExpectation) error {
	return withWorkspaceEdit(ctx, doer, productID, versionID, expected, func(txCtx context.Context, workspace *odm_model.CommitWorkspace) error {
		return removeWorkspaceChange(txCtx, workspace, filePath)
	})
}

// Discard retains workspace identity/history and cancels its file, BOM and material drafts.
func DiscardCommitWorkspace(ctx context.Context, doer *user_model.User, productID, versionID int64, expected WorkspaceExpectation) error {
	var removed []*odm_model.MaterialAttachment
	err := withWorkspaceEdit(ctx, doer, productID, versionID, expected, func(txCtx context.Context, workspace *odm_model.CommitWorkspace) error {
		records, err := odm_model.ListPendingBOMUpdateRecords(txCtx, versionID, workspace.WorkspaceUUID)
		if err != nil {
			return err
		}
		for _, record := range records {
			if err := odm_model.CancelBOMUpdateRecord(txCtx, record.ID); err != nil {
				return err
			}
		}
		if err := saveWorkspaceChanges(txCtx, workspace, []CommitWorkspaceChange{}); err != nil {
			return err
		}
		drafts, err := WorkspaceMaterialDrafts(workspace)
		if err != nil {
			return err
		}
		for _, draft := range drafts {
			removed = append(removed, draft.Files...)
		}
		if _, err = db.GetEngine(txCtx).Where("workspace_id = ? AND material_id = 0", workspace.ID).Delete(new(odm_model.MaterialAttachment)); err != nil {
			return err
		}
		if err = saveWorkspaceMaterialDrafts(txCtx, workspace, []WorkspaceMaterialDraft{}); err != nil {
			return err
		}
		workspace.Status = "discarded"
		return nil
	})
	if err == nil {
		cleanupMaterialFiles(removed)
	}
	return err
}

// Digests persist in the frozen file manifest, so recovery after Git success
// does not depend on temporary uploads surviving. They describe source bytes,
// including files that Gitea stores through LFS.
func workspaceUploadSHA256(ctx context.Context, uploadUUID string) (string, error) {
	upload, err := repo_model.GetUploadByUUID(ctx, uploadUUID)
	if err != nil {
		return "", err
	}
	file, err := os.Open(upload.LocalPath())
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	_, copyErr := io.Copy(hash, file)
	closeErr := file.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func ensureWorkspaceUploadDigests(ctx context.Context, workspace *odm_model.CommitWorkspace) error {
	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return err
	}
	changed := false
	for i := range changes {
		if changes[i].UploadUUID == "" {
			continue
		}
		digest, err := workspaceUploadSHA256(ctx, changes[i].UploadUUID)
		if err != nil {
			return err
		}
		if changes[i].ContentSHA256 != "" && changes[i].ContentSHA256 != digest {
			return fmt.Errorf("暂存文件内容已变化: %s", changes[i].Path)
		}
		if changes[i].ContentSHA256 == "" {
			changes[i].ContentSHA256 = digest
			changed = true
		}
	}
	if changed {
		return saveWorkspaceChanges(ctx, workspace, changes)
	}
	return nil
}

func validateWorkspaceUploads(ctx context.Context, workspace *odm_model.CommitWorkspace) error {
	changes, err := loadWorkspaceChanges(workspace)
	if err != nil {
		return err
	}
	for _, change := range changes {
		if change.UploadUUID == "" {
			continue
		}
		digest, err := workspaceUploadSHA256(ctx, change.UploadUUID)
		if err != nil {
			return err
		}
		if change.ContentSHA256 == "" || change.ContentSHA256 != digest {
			return fmt.Errorf("实际文件与冻结内容不一致: %s", change.Path)
		}
	}
	return nil
}
