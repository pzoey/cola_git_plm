// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// workspaceUploadReader supplies the multipart.File Close method for in-memory uploads.
type workspaceUploadReader struct{ *bytes.Reader }

func (workspaceUploadReader) Close() error { return nil }

func insertConcurrencyWorkspace(t *testing.T, env *taskTestEnv, versionID, ownerID int64, files bool) *odm_model.CommitWorkspace {
	t.Helper()
	changes := "[]"
	if files {
		changes = `[{"path":"test.md","operation":"delete","base_blob_sha":"test-blob","size":0}]`
	}
	workspace := &odm_model.CommitWorkspace{
		WorkspaceUUID: uuid.NewString(), ProductID: env.Product.ID, ProductVersionID: versionID,
		RepoID: env.Product.RepoID, OwnerUserID: ownerID, BranchName: env.Version.BranchName,
		BaseCommitID: strings.Repeat("a", 40), ChangesJSON: changes, Status: ODMWorkspaceStatusOpen,
	}
	_, err := db.GetEngine(t.Context()).Insert(workspace)
	require.NoError(t, err)
	return workspace
}

func workspaceExpected(workspace *odm_model.CommitWorkspace) WorkspaceExpectation {
	return WorkspaceExpectation{ID: workspace.ID, UUID: workspace.WorkspaceUUID, Revision: workspace.WorkspaceRevision}
}

// Two browser sessions read revision zero. The first file mutation wins; the
// stale file/BOM mutation cannot run its callback or overwrite the new list.
func TestWorkspaceCASFilesAndBOM(t *testing.T) {
	env := setupTaskTestEnv(t)
	workspace := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	expected := workspaceExpected(workspace)
	write := func(txCtx context.Context, current *odm_model.CommitWorkspace) error {
		return saveWorkspaceChanges(txCtx, current, []CommitWorkspaceChange{{Path: "first.md", Operation: "delete"}})
	}
	require.NoError(t, withWorkspaceEdit(t.Context(), env.Doer, env.Product.ID, env.Version.ID, expected, write))
	called := false
	err := withWorkspaceEdit(t.Context(), env.Doer, env.Product.ID, env.Version.ID, expected, func(context.Context, *odm_model.CommitWorkspace) error { called = true; return nil })
	require.ErrorIs(t, err, odm_model.ErrWorkspaceConflict)
	assert.False(t, called)
	current := new(odm_model.CommitWorkspace)
	_, err = db.GetEngine(t.Context()).ID(workspace.ID).Get(current)
	require.NoError(t, err)
	assert.EqualValues(t, 1, current.WorkspaceRevision)
	assert.Contains(t, current.ChangesJSON, "first.md")
	assert.Len(t, current.ContentHash, 64)
	// Public BOM API must reject a file-stale revision too.
	err = CreateBOMLineChange(t.Context(), env.Version.ID, env.Doer.ID, BOMLineInput{}, expected)
	require.ErrorIs(t, err, odm_model.ErrWorkspaceConflict)
}

func TestWorkspaceConcurrentEditors(t *testing.T) {
	env := setupTaskTestEnv(t)
	workspace := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := range 2 {
		go func() {
			<-start
			results <- withWorkspaceEdit(t.Context(), env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(workspace), func(txCtx context.Context, current *odm_model.CommitWorkspace) error {
				return saveWorkspaceChanges(txCtx, current, []CommitWorkspaceChange{{Path: fmt.Sprintf("writer-%d.md", i), Operation: "delete"}})
			})
		}()
	}
	close(start)
	wins := 0
	for range 2 {
		if err := <-results; err == nil {
			wins++
		}
	}
	assert.Equal(t, 1, wins)
	current := new(odm_model.CommitWorkspace)
	_, err := db.GetEngine(t.Context()).ID(workspace.ID).Get(current)
	require.NoError(t, err)
	assert.EqualValues(t, 1, current.WorkspaceRevision)
	changes, err := loadWorkspaceChanges(current)
	require.NoError(t, err)
	require.Len(t, changes, 1)
}

func TestWorkspaceEditRollback(t *testing.T) {
	env := setupTaskTestEnv(t)
	workspace := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	failure := errors.New("injected failure after BOM write")
	err := withWorkspaceEdit(t.Context(), env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(workspace), func(txCtx context.Context, current *odm_model.CommitWorkspace) error {
		if err := odm_model.CreateBOMUpdateRecord(txCtx, &odm_model.BOMUpdateRecord{
			ProductVersionID: env.Version.ID, WorkspaceUUID: current.WorkspaceUUID, CreatedBy: env.Doer.ID,
			Operation: odm_model.BOMOperationCreate, AfterData: `{"material_id":1,"quantity":"1","unit":"g"}`,
		}); err != nil {
			return err
		}
		return failure
	})
	require.ErrorIs(t, err, failure)
	current := new(odm_model.CommitWorkspace)
	_, err = db.GetEngine(t.Context()).ID(workspace.ID).Get(current)
	require.NoError(t, err)
	assert.Zero(t, current.WorkspaceRevision)
	records, err := odm_model.ListPendingBOMUpdateRecords(t.Context(), env.Version.ID, workspace.WorkspaceUUID)
	require.NoError(t, err)
	assert.Empty(t, records)
}

func TestWorkspaceFreezeExcludesOtherBatchAndOldEdits(t *testing.T) {
	env := setupTaskTestEnv(t)
	a := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, true)
	b := insertConcurrencyWorkspace(t, env, env.Version.ID, env.User2.ID, true)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, item := range []struct {
		workspace *odm_model.CommitWorkspace
		second    bool
	}{{a, false}, {b, true}} {
		go func() {
			<-start
			doer := env.Doer
			if item.second {
				doer = env.User2
			}
			_, err := FreezeWorkspaceForApproval(t.Context(), doer, env.Product.ID, env.Version.ID, workspaceExpected(item.workspace))
			results <- err
		}()
	}
	close(start)
	wins := 0
	for range 2 {
		if err := <-results; err == nil {
			wins++
		}
	}
	assert.Equal(t, 1, wins)
	version, err := odm_model.GetProductVersionByID(t.Context(), env.Version.ID)
	require.NoError(t, err)
	require.NotZero(t, version.ActiveWorkspaceID)
	frozen := a
	doer := env.Doer
	if version.ActiveWorkspaceID == b.ID {
		frozen = b
		doer = env.User2
	}
	err = withWorkspaceEdit(t.Context(), doer, env.Product.ID, env.Version.ID, workspaceExpected(frozen), func(context.Context, *odm_model.CommitWorkspace) error {
		t.Error("frozen edit reached callback")
		return nil
	})
	require.ErrorIs(t, err, odm_model.ErrWorkspaceConflict)
	_, err = freezeWorkspace(t.Context(), doer, env.Product.ID, env.Version.ID, workspaceExpected(frozen), ODMWorkspaceStatusCommitting, "duplicate")
	require.ErrorIs(t, err, odm_model.ErrWorkspaceConflict)
	// A second version has its own independent slot.
	other := insertConcurrencyWorkspace(t, env, env.Version2.ID, env.Doer.ID, true)
	_, err = FreezeWorkspaceForApproval(t.Context(), env.Doer, env.Product.ID, env.Version2.ID, workspaceExpected(other))
	// Version2 belongs to Product2: a forged cross-product target must be rejected.
	require.Error(t, err)
	other.ProductID, other.RepoID = env.Product2.ID, env.Product2.RepoID
	_, err = db.GetEngine(t.Context()).ID(other.ID).Cols("product_id", "repo_id").Update(other)
	require.NoError(t, err)
	_, err = FreezeWorkspaceForApproval(t.Context(), env.Doer, env.Product2.ID, env.Version2.ID, workspaceExpected(other))
	require.NoError(t, err)
	_, err = CreateProductRelease(t.Context(), env.Product.ID, env.Version.ID, "blocked", env.Doer.ID)
	require.ErrorContains(t, err, "活动批次")
}

func TestWorkspaceResetReleasesOnlyOriginalBatch(t *testing.T) {
	env := setupTaskTestEnv(t)
	a := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, true)
	b := insertConcurrencyWorkspace(t, env, env.Version.ID, env.User2.ID, false)
	for _, workspace := range []*odm_model.CommitWorkspace{a, b} {
		require.NoError(t, odm_model.CreateBOMUpdateRecord(t.Context(), &odm_model.BOMUpdateRecord{ProductVersionID: env.Version.ID, WorkspaceUUID: workspace.WorkspaceUUID, CreatedBy: workspace.OwnerUserID, Operation: odm_model.BOMOperationCreate, AfterData: `{"material_id":1,"quantity":"1","unit":"g"}`}))
	}
	frozen, err := freezeWorkspace(t.Context(), env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(a), ODMWorkspaceStatusCommitting, "test intent")
	require.NoError(t, err)
	other, err := odm_model.ListPendingBOMUpdateRecords(t.Context(), env.Version.ID, b.WorkspaceUUID)
	require.NoError(t, err)
	require.Len(t, other, 1)
	require.NoError(t, odm_model.WithProductVersionCoordination(t.Context(), env.Version.ID, func(txCtx context.Context, _ *odm_model.ProductVersion) error {
		return resetFrozenWorkspace(txCtx, frozen)
	}))
	version, err := odm_model.GetProductVersionByID(t.Context(), env.Version.ID)
	require.NoError(t, err)
	assert.Zero(t, version.ActiveWorkspaceID)
	current := new(odm_model.CommitWorkspace)
	_, err = db.GetEngine(t.Context()).ID(a.ID).Get(current)
	require.NoError(t, err)
	assert.Equal(t, ODMWorkspaceStatusOpen, current.Status)
	assert.EqualValues(t, 1, current.WorkspaceRevision)
	err = RemoveWorkspaceChange(t.Context(), env.Doer, env.Product.ID, env.Version.ID, "test.md", workspaceExpected(a))
	require.ErrorIs(t, err, odm_model.ErrWorkspaceConflict)
}

func TestWorkspaceCompletedRetryKeepsOriginalSHA(t *testing.T) {
	env := setupTaskTestEnv(t)
	old := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	old.Status, old.CommitSHA = ODMWorkspaceStatusCompleted, strings.Repeat("b", 40)
	_, err := db.GetEngine(t.Context()).ID(old.ID).Cols("status", "commit_sha").Update(old)
	require.NoError(t, err)
	current := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, true)
	_, err = freezeWorkspace(t.Context(), env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(current), ODMWorkspaceStatusCommitting, "current intent")
	require.NoError(t, err)
	sha, err := CommitODMWorkspace(t.Context(), env.Doer, env.Product.ID, env.Version.ID, "old retry", "其他", "retry", "", workspaceExpected(old))
	require.NoError(t, err)
	assert.Equal(t, old.CommitSHA, sha)
	sha, err = RecoverODMWorkspace(t.Context(), env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(old))
	require.NoError(t, err)
	assert.Equal(t, old.CommitSHA, sha)
	version, err := odm_model.GetProductVersionByID(t.Context(), env.Version.ID)
	require.NoError(t, err)
	assert.Equal(t, current.ID, version.ActiveWorkspaceID)
}

// A failed/cleaned temporary upload must not prevent verification of an already
// frozen manifest and the original BOM batch during recovery.
func TestWorkspaceFrozenFileDigestSurvivesUploadLoss(t *testing.T) {
	env := setupTaskTestEnv(t)
	workspace := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	upload, err := repo_model.NewUpload(t.Context(), "new.md", nil, workspaceUploadReader{bytes.NewReader([]byte("original content"))})
	require.NoError(t, err)
	t.Cleanup(func() { _ = repo_model.DeleteUploadByUUID(context.Background(), upload.UUID) })
	require.NoError(t, RegisterWorkspaceUploads(t.Context(), env.Doer, env.Product.ID, env.Version.ID,
		[]WorkspaceUploadInput{{Upload: upload, Path: "new.md", Operation: "create", Size: 16}}, workspaceExpected(workspace)))
	current := new(odm_model.CommitWorkspace)
	_, err = db.GetEngine(t.Context()).ID(workspace.ID).Get(current)
	require.NoError(t, err)
	// Detect source bytes that changed without a content revision.
	require.NoError(t, os.WriteFile(upload.LocalPath(), []byte("tampered"), 0o600))
	_, err = freezeWorkspace(t.Context(), env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(current), ODMWorkspaceStatusCommitting, "intent")
	require.Error(t, err)
	version, err := odm_model.GetProductVersionByID(t.Context(), env.Version.ID)
	require.NoError(t, err)
	assert.Zero(t, version.ActiveWorkspaceID)
	require.NoError(t, os.WriteFile(upload.LocalPath(), []byte("original content"), 0o600))
	frozen, err := freezeWorkspace(t.Context(), env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(current), ODMWorkspaceStatusCommitting, "intent")
	require.NoError(t, err)
	require.NoError(t, repo_model.DeleteUploadByUUID(t.Context(), upload.UUID))
	hash, err := workspaceContentHash(t.Context(), frozen)
	require.NoError(t, err)
	assert.Equal(t, frozen.FrozenContentHash, hash)
}

func TestWorkspaceDisplayReleasesOnlyCompletedActivityPointer(t *testing.T) {
	env := setupTaskTestEnv(t)
	useFixtureBranchForWorkspace(t, env)
	completed := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	completed.Status = ODMWorkspaceStatusCompleted
	completed.CommitSHA = strings.Repeat("e", 40)
	_, err := db.GetEngine(t.Context()).ID(completed.ID).Cols("status", "commit_sha").Update(completed)
	require.NoError(t, err)
	require.NoError(t, odm_model.WithProductVersionCoordination(t.Context(), env.Version.ID, func(txCtx context.Context, _ *odm_model.ProductVersion) error {
		return odm_model.AcquireWorkspaceActivity(txCtx, env.Version.ID, completed.ID)
	}))
	shown, _, err := GetCommitWorkspaceForDisplay(t.Context(), env.Doer, env.Product.ID, env.Version.ID)
	require.NoError(t, err)
	assert.NotEqual(t, completed.ID, shown.ID)
	assert.Equal(t, ODMWorkspaceStatusOpen, shown.Status)
	version, err := odm_model.GetProductVersionByID(t.Context(), env.Version.ID)
	require.NoError(t, err)
	assert.Zero(t, version.ActiveWorkspaceID)
}

func TestWorkspaceExpectationRejectsMismatchedRowID(t *testing.T) {
	env := setupTaskTestEnv(t)
	workspace := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	expected := workspaceExpected(workspace)
	expected.ID++
	_, err := getExpectedWorkspace(t.Context(), env.Doer, env.Product.ID, env.Version.ID, expected)
	require.ErrorIs(t, err, odm_model.ErrWorkspaceConflict)
}

func TestCommittedBOMBatchRejectsPartialStatus(t *testing.T) {
	env := setupTaskTestEnv(t)
	workspace := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	commitSHA := strings.Repeat("d", 40)
	for _, status := range []string{odm_model.BOMUpdateCommitting, odm_model.BOMUpdateCommitted} {
		_, err := db.GetEngine(t.Context()).Insert(&odm_model.BOMUpdateRecord{
			ProductVersionID: env.Version.ID, WorkspaceUUID: workspace.WorkspaceUUID,
			Operation:    odm_model.BOMOperationCreate,
			AfterData:    `{"material_id":1,"quantity":"1","unit":"g"}`,
			UpdateStatus: status, CommitSHA: commitSHA, CreatedBy: env.Doer.ID,
		})
		require.NoError(t, err)
	}
	err := ApplyCommittedBOMChanges(t.Context(), env.Version.ID, workspace.WorkspaceUUID, commitSHA)
	require.ErrorContains(t, err, "部分已应用状态")
}

func TestCommittedBOMBatchRecoveryIsIdempotent(t *testing.T) {
	env := setupTaskTestEnv(t)
	workspace := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	bom := &odm_model.BOM{ProductVersionID: env.Version.ID, MaterialID: 1, Quantity: "1", Unit: "g"}
	_, err := db.GetEngine(t.Context()).Insert(bom)
	require.NoError(t, err)
	commitSHA := strings.Repeat("c", 40)
	record := &odm_model.BOMUpdateRecord{
		ProductVersionID: env.Version.ID, WorkspaceUUID: workspace.WorkspaceUUID, BOMID: bom.ID,
		Operation:    odm_model.BOMOperationUpdate,
		BeforeData:   `{"material_id":1,"quantity":"1","unit":"g","remark":""}`,
		AfterData:    `{"material_id":1,"quantity":"2","unit":"g","remark":"updated"}`,
		UpdateStatus: odm_model.BOMUpdateCommitting, CommitSHA: commitSHA, CreatedBy: env.Doer.ID,
	}
	_, err = db.GetEngine(t.Context()).Insert(record)
	require.NoError(t, err)

	require.NoError(t, ApplyCommittedBOMChanges(t.Context(), env.Version.ID, workspace.WorkspaceUUID, commitSHA))
	require.NoError(t, ApplyCommittedBOMChanges(t.Context(), env.Version.ID, workspace.WorkspaceUUID, commitSHA))
	current := new(odm_model.BOM)
	has, err := db.GetEngine(t.Context()).ID(bom.ID).Get(current)
	require.NoError(t, err)
	require.True(t, has)
	assert.Equal(t, "2", current.Quantity)
	assert.Equal(t, "updated", current.Remark)
	savedRecord := new(odm_model.BOMUpdateRecord)
	has, err = db.GetEngine(t.Context()).ID(record.ID).Get(savedRecord)
	require.NoError(t, err)
	require.True(t, has)
	assert.Equal(t, odm_model.BOMUpdateCommitted, savedRecord.UpdateStatus)
	assert.Equal(t, commitSHA, savedRecord.CommitSHA)
}

func TestWorkspaceReprepareBaselinePreservesStagedContent(t *testing.T) {
	env := setupTaskTestEnv(t)
	useFixtureBranchForWorkspace(t, env)
	workspace := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, true)
	workspace.BaseCommitID = strings.Repeat("a", 40)
	workspace.ContentHash = ""
	_, err := db.GetEngine(t.Context()).ID(workspace.ID).Cols("base_commit_id", "content_hash").Update(workspace)
	require.NoError(t, err)

	newBase, err := ReprepareODMWorkspaceBase(t.Context(), env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(workspace))
	require.NoError(t, err)
	require.NotEmpty(t, newBase)
	assert.NotEqual(t, strings.Repeat("a", 40), newBase)

	current := new(odm_model.CommitWorkspace)
	_, err = db.GetEngine(t.Context()).ID(workspace.ID).Get(current)
	require.NoError(t, err)
	assert.Equal(t, newBase, current.BaseCommitID)
	assert.EqualValues(t, workspace.WorkspaceRevision+1, current.WorkspaceRevision)
	assert.Equal(t, ODMWorkspaceStatusOpen, current.Status)
	assert.Equal(t, workspace.ChangesJSON, current.ChangesJSON)
	hash, err := workspaceContentHash(t.Context(), current)
	require.NoError(t, err)
	assert.Equal(t, hash, current.ContentHash)
	assert.Empty(t, current.CommitSHA)
}

func TestWorkspaceCoordinationRollsBackActivity(t *testing.T) {
	env := setupTaskTestEnv(t)
	workspace := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	failure := errors.New("injected process/transaction failure before intent commit")
	err := odm_model.WithProductVersionCoordination(t.Context(), env.Version.ID, func(txCtx context.Context, _ *odm_model.ProductVersion) error {
		if err := odm_model.AcquireWorkspaceActivity(txCtx, env.Version.ID, workspace.ID); err != nil {
			return err
		}
		return failure
	})
	require.ErrorIs(t, err, failure)
	version, err := odm_model.GetProductVersionByID(t.Context(), env.Version.ID)
	require.NoError(t, err)
	assert.Zero(t, version.ActiveWorkspaceID)
	require.Error(t, odm_model.CASWorkspaceEdit(t.Context(), workspace.ID, 0))
	require.NoError(t, odm_model.WithProductVersionCoordination(t.Context(), env.Version.ID, func(txCtx context.Context, _ *odm_model.ProductVersion) error {
		if err := odm_model.AcquireWorkspaceActivity(txCtx, env.Version.ID, workspace.ID); err != nil {
			return err
		}
		if err := odm_model.CASWorkspaceEdit(txCtx, workspace.ID, 0); err != nil {
			return err
		}
		return odm_model.ReleaseWorkspaceActivity(txCtx, env.Version.ID, workspace.ID)
	}))
}

// These two tests read real Git/branch metadata. The repository fixture uses
// master, while synthetic concurrency-only workspaces may use any branch name.
func useFixtureBranchForWorkspace(t *testing.T, env *taskTestEnv) {
	t.Helper()
	repo, err := repo_model.GetRepositoryByID(t.Context(), env.Product.RepoID)
	require.NoError(t, err)
	branch, err := git_model.GetBranchExisting(t.Context(), repo.ID, repo.DefaultBranch)
	require.NoError(t, err)
	env.Version.BranchName = branch.Name
	env.Version.BranchID = branch.ID
	_, err = db.GetEngine(t.Context()).ID(env.Version.ID).Cols("branch_name", "branch_id").Update(env.Version)
	require.NoError(t, err)
}
