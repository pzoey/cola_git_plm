package odm

import (
	"bytes"
	"context"
	"fmt"
	"gitea.dev/modules/git/gitcmd"
	"gitea.dev/modules/setting"
	"image"
	"image/png"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	repo_model "gitea.dev/models/repo"
	user_model "gitea.dev/models/user"
	git_module "gitea.dev/modules/git"
	"github.com/stretchr/testify/require"
)

func materialInputForTest(t *testing.T, code string) MaterialInput {
	t.Helper()
	installLock := setting.InstallLock
	setting.InstallLock = true
	err := InitializeDictionaries(t.Context())
	setting.InstallLock = installLock
	require.NoError(t, err)
	cat := &odm_model.Category{Name: "询价物料分类", CategoryType: odm_model.CategoryTypeMaterial, Status: "enabled"}
	_, err = db.GetEngine(t.Context()).Insert(cat)
	require.NoError(t, err)
	return MaterialInput{MaterialCode: code, MaterialName: "测试物料", CategoryID: cat.ID, Unit: "个", Model: "M1", Manufacturer: "制造商", Status: "enabled"}
}
func materialSupplierForTest(t *testing.T, code string) *odm_model.Supplier {
	t.Helper()
	s := &odm_model.Supplier{SupplierCode: code, SupplierName: code, Status: "enabled"}
	_, err := db.GetEngine(t.Context()).Insert(s)
	require.NoError(t, err)
	return s
}
func TestMaterialInquiryHistoryAndAtomicBatch(t *testing.T) {
	doer, _, _ := requirementTestEnv(t)
	ctx := t.Context()
	input := materialInputForTest(t, "RFQ-M1")
	m, err := SaveMaterialRecord(ctx, doer, 0, input, nil, requirementTestFiles(t, "drawing.pdf"), nil)
	require.NoError(t, err)
	require.Equal(t, "pending", m.InquiryStatus)
	m2, err := createMaterialRecord(ctx, MaterialInput{MaterialCode: "RFQ-M2", MaterialName: "第二物料", CategoryID: input.CategoryID, Unit: "个", CreatedBy: doer.ID}, nil)
	require.NoError(t, err)
	s1 := materialSupplierForTest(t, "S1")
	s2 := materialSupplierForTest(t, "S2")
	request := MaterialInquiryInput{MaterialID: m.ID, Subject: "第一次询价", SupplierIDs: []int64{s1.ID, s2.ID}}
	inquiries, err := CreateMaterialInquiries(ctx, doer, []MaterialInquiryInput{request}, requirementTestFiles(t, "rfq.pdf"))
	require.NoError(t, err)
	require.Len(t, inquiries, 1)
	inq, err := GetMaterialInquiry(ctx, doer, inquiries[0].ID)
	require.NoError(t, err)
	require.Len(t, inq.Quotes, 2)
	require.Len(t, inq.Attachments, 1)
	quote := MaterialQuoteInput{Price: "12.123456", Currency: "CNY", PriceUnit: "piece", QuoteDate: time.Now().Format("2006-01-02"), ValidUntil: time.Now().AddDate(0, 0, 30).Format("2006-01-02")}
	require.NoError(t, RecordMaterialQuote(ctx, doer, inq.ID, s1.ID, quote, requirementTestFiles(t, "quote.pdf")))
	quote.Price = "11.000001"
	require.NoError(t, RecordMaterialQuote(ctx, doer, inq.ID, s1.ID, quote, nil))
	history, err := ListMaterialInquiries(ctx, doer, m.ID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Len(t, history[0].Quotes, 4)
	require.Equal(t, "11.000001", history[0].Quotes[0].Price)
	require.Equal(t, "12.123456", history[0].Quotes[1].Price)
	require.Len(t, history[0].Quotes[1].Attachments, 1)
	// T09 (t114u): one processing inquiry per material, no override.
	_, err = CreateMaterialInquiries(ctx, doer, []MaterialInquiryInput{request}, nil)
	require.ErrorContains(t, err, "已有进行中的询价单")
	history, err = ListMaterialInquiries(ctx, doer, m.ID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	// Choosing the cheaper newest quote as the effective price, then the
	// inquiry can be completed and the material follows it.
	inq, err = GetMaterialInquiry(ctx, doer, inq.ID)
	require.NoError(t, err)
	require.Len(t, inq.Latest, 1, "only suppliers that quoted are compared")
	require.Equal(t, "11.000001", inq.Latest[0].Price)
	require.Equal(t, "piece", inq.Latest[0].PriceUnit)
	require.ErrorContains(t, SetInquiryEffectiveQuote(ctx, doer, inq.ID, history[0].Quotes[1].ID), "最新的一次报价")
	require.NoError(t, SetInquiryEffectiveQuote(ctx, doer, inq.ID, inq.Latest[0].ID))
	require.NoError(t, ChangeInquiryStatus(ctx, doer, inq.ID, "completed"))
	m, err = GetMaterial(ctx, m.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", m.InquiryStatus, "the material follows its inquiry")
	require.NoError(t, ChangeInquiryStatus(ctx, doer, inq.ID, "processing"))
	quote.PriceUnit = "kilogram"
	require.NoError(t, RecordMaterialQuote(ctx, doer, inq.ID, s1.ID, quote, nil))
	inq, err = GetMaterialInquiry(ctx, doer, inq.ID)
	require.NoError(t, err)
	require.Zero(t, inq.EffectiveQuoteID)
	require.Equal(t, "kilogram", inq.Latest[0].PriceUnit)
	history, err = ListMaterialInquiries(ctx, doer, m.ID)
	require.NoError(t, err)
	require.NoError(t, SetMaterialInquiryStatus(ctx, doer, m.ID, "completed"))
	m, err = GetMaterial(ctx, m.ID)
	require.NoError(t, err)
	require.Equal(t, "completed", m.InquiryStatus)
	require.Equal(t, "processing", history[0].Status, "the manual material status does not change the inquiry")
	before, err := db.GetEngine(ctx).Count(new(odm_model.MaterialInquiry))
	require.NoError(t, err)
	_, err = CreateMaterialInquiries(ctx, doer, []MaterialInquiryInput{{MaterialID: m2.ID, Subject: "新询价", SupplierIDs: []int64{s1.ID}}, {MaterialID: m.ID, Subject: "", SupplierIDs: []int64{s2.ID}}}, nil)
	require.Error(t, err)
	after, err := db.GetEngine(ctx).Count(new(odm_model.MaterialInquiry))
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Error(t, RemoveMaterial(ctx, m.ID))
	require.Error(t, RemoveSupplier(ctx, s1.ID))
	_, err = GetMaterialInquiry(ctx, nil, inq.ID)
	require.Error(t, err)
	quote.Price = "NaN"
	require.Error(t, RecordMaterialQuote(ctx, doer, inq.ID, s1.ID, quote, nil))
}
func TestWorkspaceMaterialDraftRevokeRecoverAndApply(t *testing.T) {
	_, _, store := requirementTestEnv(t)
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	input := materialInputForTest(t, "WS-M1")
	w := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	require.NoError(t, StageWorkspaceMaterial(ctx, env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(w), input, nil, requirementTestFiles(t, "draft.pdf")))
	count, err := db.GetEngine(ctx).Count(new(odm_model.Material))
	require.NoError(t, err)
	require.Zero(t, count, "stage must not create formal master data")
	*w = odm_model.CommitWorkspace{ID: w.ID}
	_, err = db.GetEngine(ctx).ID(w.ID).Get(w)
	require.NoError(t, err)
	drafts, err := WorkspaceMaterialDrafts(w)
	require.NoError(t, err)
	require.Len(t, drafts, 1)
	files, err := db.GetEngine(ctx).Where("workspace_id = ?", w.ID).Count(new(odm_model.MaterialAttachment))
	require.NoError(t, err)
	require.EqualValues(t, 1, files)
	_, err = GetReadableMaterialFile(ctx, &user_model.User{ID: 999999}, drafts[0].Files[0].ID)
	require.Error(t, err)
	require.Error(t, StageWorkspaceMaterial(ctx, env.Doer, env.Product.ID, env.Version.ID, WorkspaceExpectation{ID: w.ID, UUID: w.WorkspaceUUID, Revision: 0}, input, nil, nil))
	require.NoError(t, CancelWorkspaceMaterial(ctx, env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(w), drafts[0].UUID))
	require.Empty(t, store.objects)
	*w = odm_model.CommitWorkspace{ID: w.ID}
	_, err = db.GetEngine(ctx).ID(w.ID).Get(w)
	require.NoError(t, err)
	require.NoError(t, StageWorkspaceMaterial(ctx, env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(w), input, nil, nil))
	*w = odm_model.CommitWorkspace{ID: w.ID}
	_, err = db.GetEngine(ctx).ID(w.ID).Get(w)
	require.NoError(t, err)
	frozen, err := freezeWorkspace(ctx, env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(w), ODMWorkspaceStatusCommitting, "物料建档")
	require.NoError(t, err)
	require.NoError(t, odm_model.WithProductVersionCoordination(ctx, env.Version.ID, func(tx context.Context, _ *odm_model.ProductVersion) error { return resetFrozenWorkspace(tx, frozen) }))
	*w = odm_model.CommitWorkspace{ID: w.ID}
	_, err = db.GetEngine(ctx).ID(w.ID).Get(w)
	require.NoError(t, err)
	require.Equal(t, ODMWorkspaceStatusOpen, w.Status)
	drafts, err = WorkspaceMaterialDrafts(w)
	require.NoError(t, err)
	require.Len(t, drafts, 1)
	frozen, err = freezeWorkspace(ctx, env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(w), ODMWorkspaceStatusCommitting, "物料建档重试")
	require.NoError(t, err)
	require.NoError(t, persistWorkspaceCommitSHA(ctx, frozen, strings.Repeat("a", 40)))
	require.NoError(t, applyWorkspaceMaterials(ctx, frozen))
	require.NoError(t, applyWorkspaceMaterials(ctx, frozen))
	count, err = db.GetEngine(ctx).Count(new(odm_model.Material))
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	bomCount, err := db.GetEngine(ctx).Count(new(odm_model.BOM))
	require.NoError(t, err)
	require.Zero(t, bomCount, "master creation must not create BOM links")
}
func TestProductWorkbenchTasksAndHistory(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	var err error
	for i := range 7 {
		task := newWorkTask(env, "按到期排序")
		task.TaskCode = strings.Repeat("T", i+1)
		task.ProductID = env.Product.ID
		task.ProductVersionID = env.Version.ID
		task.DueAt = time.Now().Add(time.Duration(7-i) * time.Hour)
		_, err := db.GetEngine(ctx).Insert(task)
		require.NoError(t, err)
	}
	tasks, err := ProductWorkbenchTasks(ctx, env.Doer, env.Version.ID)
	require.NoError(t, err)
	require.Len(t, tasks, 5)
	require.True(t, tasks[0].DueAt.Before(tasks[1].DueAt))
	w := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
	history, err := ProductWorkspaceHistory(ctx, env.User2, env.Version.ID)
	require.NoError(t, err)
	require.Len(t, history, 1)
	require.Equal(t, w.ID, history[0].Workspace.ID)
	require.Equal(t, "暂存", history[0].StatusLabel)
	require.Empty(t, history[0].Workspace.CommitSHA)
	require.NoError(t, LinkWorkspaceTask(ctx, env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(w), tasks[0].ID))
	*w = odm_model.CommitWorkspace{ID: w.ID}
	_, err = db.GetEngine(ctx).ID(w.ID).Get(w)
	require.NoError(t, err)
	require.Equal(t, tasks[0].ID, w.TaskID)
	require.Error(t, LinkWorkspaceTask(ctx, env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(w), tasks[1].ID))
}

func TestWorkspaceMaterialRealGitCommitAndRecovery(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	input := materialInputForTest(t, "REAL-M1")
	repo, err := repo_model.GetRepositoryByID(ctx, env.Product.RepoID)
	require.NoError(t, err)
	originalHead, err := workspaceBranchHead(ctx, repo, repo.DefaultBranch)
	require.NoError(t, err)
	gitRepo, err := git_module.OpenRepository(ctx, repo)
	require.NoError(t, err)
	initialHead := originalHead
	t.Cleanup(func() {
		require.NoError(t, git_module.UpdateRef(context.Background(), gitRepo, "refs/heads/"+repo.DefaultBranch, initialHead))
		gitRepo.Close()
	})
	env.Version.BranchName = repo.DefaultBranch
	_, err = db.GetEngine(ctx).ID(env.Version.ID).Cols("branch_name").Update(env.Version)
	require.NoError(t, err)
	newDraft := func(code string) *odm_model.CommitWorkspace {
		w := insertConcurrencyWorkspace(t, env, env.Version.ID, env.Doer.ID, false)
		w.BranchName = repo.DefaultBranch
		w.BaseCommitID = originalHead
		_, err := db.GetEngine(ctx).ID(w.ID).Cols("branch_name", "base_commit_id").Update(w)
		require.NoError(t, err)
		input.MaterialCode = code
		require.NoError(t, StageWorkspaceMaterial(ctx, env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(w), input, nil, nil))
		id := w.ID
		w = new(odm_model.CommitWorkspace)
		_, err = db.GetEngine(ctx).ID(id).Get(w)
		require.NoError(t, err)
		return w
	}
	w := newDraft("REAL-M1")
	rejectHooks := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(rejectHooks, "pre-receive"), []byte("#!/bin/sh\nexit 1\n"), 0o755))
	require.NoError(t, gitcmd.NewCommand("config", "core.hooksPath").AddDynamicArguments(rejectHooks).WithRepo(repo).RunWithStderr(ctx))
	failedSHA, failedErr := CommitODMWorkspace(ctx, env.Doer, env.Product.ID, env.Version.ID, "失败建档", "资料完善", "验证回滚", "", workspaceExpected(w))
	require.Error(t, failedErr)
	require.Empty(t, failedSHA)
	failedCount, err := db.GetEngine(ctx).Count(new(odm_model.Material))
	require.NoError(t, err)
	require.Zero(t, failedCount)
	id := w.ID
	w = new(odm_model.CommitWorkspace)
	_, err = db.GetEngine(ctx).ID(id).Get(w)
	require.NoError(t, err)
	require.Equal(t, ODMWorkspaceStatusOpen, w.Status)
	require.NoError(t, gitcmd.NewCommand("config", "core.hooksPath").AddDynamicArguments(t.TempDir()).WithRepo(repo).RunWithStderr(ctx))
	t.Cleanup(func() {
		_ = gitcmd.NewCommand("config", "--unset", "core.hooksPath").WithRepo(repo).RunWithStderr(context.Background())
	})

	sha, err := CommitODMWorkspace(ctx, env.Doer, env.Product.ID, env.Version.ID, "物料建档", "资料完善", "补充物料", "", workspaceExpected(w))
	require.NoError(t, err)
	require.NotEmpty(t, sha)
	commit, err := gitRepo.GetCommit(ctx, sha)
	require.NoError(t, err)
	require.Contains(t, commit.MessageUTF8(), w.WorkspaceUUID)
	count, err := db.GetEngine(ctx).Count(new(odm_model.Material))
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	again, err := CommitODMWorkspace(ctx, env.Doer, env.Product.ID, env.Version.ID, "物料建档", "资料完善", "补充物料", "", workspaceExpected(w))
	require.NoError(t, err)
	require.Equal(t, sha, again)
	originalHead = sha
	w = newDraft("REAL-M2")
	frozen, err := freezeWorkspace(ctx, env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(w), ODMWorkspaceStatusCommitting, "恢复物料建档")
	require.NoError(t, err)
	sha, err = createWorkspaceGitCommit(ctx, env.Doer, frozen, repo)
	require.NoError(t, err)
	// Simulate the process dying after Git success, before persisting its SHA or
	// creating the material. Recovery must discover that same UUID commit.
	count, err = db.GetEngine(ctx).Count(new(odm_model.Material))
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	recovered, err := RecoverODMWorkspace(ctx, env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(w))
	require.NoError(t, err)
	require.Equal(t, sha, recovered)
	count, err = db.GetEngine(ctx).Count(new(odm_model.Material))
	require.NoError(t, err)
	require.EqualValues(t, 2, count)
	recovered, err = RecoverODMWorkspace(ctx, env.Doer, env.Product.ID, env.Version.ID, workspaceExpected(w))
	require.NoError(t, err)
	require.Equal(t, sha, recovered)
}

func TestMaterialFilesPermissionsAndRollback(t *testing.T) {
	doer, _, store := requirementTestEnv(t)
	ctx := t.Context()
	input := materialInputForTest(t, "FILES1")
	m, err := SaveMaterialRecord(ctx, doer, 0, input, nil, requirementTestFiles(t, "one.pdf"), nil)
	require.NoError(t, err)
	files, err := ListMaterialFiles(ctx, m.ID, 0, 0)
	require.NoError(t, err)
	require.Len(t, files, 1)
	_, err = GetReadableMaterialFile(ctx, nil, files[0].ID)
	require.Error(t, err)
	other := &user_model.User{ID: 2}
	_, err = GetReadableMaterialFile(ctx, other, files[0].ID)
	require.NoError(t, err, "enabled master data is shared among signed-in users")
	_, err = SaveMaterialRecord(ctx, doer, m.ID, input, nil, nil, []int64{files[0].ID + 999})
	require.Error(t, err)
	store.failAt = store.writes + 2
	_, err = SaveMaterialRecord(ctx, doer, m.ID, input, nil, requirementTestFiles(t, "a.pdf", "b.pdf"), nil)
	require.Error(t, err)
	require.Len(t, store.objects, 1, "partial storage failure cleans only new objects")
	_, err = db.GetEngine(ctx).ID(m.ID).Cols("status").Update(&odm_model.Material{Status: "disabled"})
	require.NoError(t, err)
	_, err = GetReadableMaterialFile(ctx, other, files[0].ID)
	require.Error(t, err, "disabled material files use the same access gate")
}
func TestMaterialProductBatchInquiries(t *testing.T) {
	env := setupTaskTestEnv(t)
	ctx := t.Context()
	input := materialInputForTest(t, "BATCH1")
	input.CreatedBy = env.Doer.ID
	m1, err := createMaterialRecord(ctx, input, nil)
	require.NoError(t, err)
	input.MaterialCode = "BATCH2"
	m2, err := createMaterialRecord(ctx, input, nil)
	require.NoError(t, err)
	input.MaterialCode = "OUTSIDE"
	outside, err := createMaterialRecord(ctx, input, nil)
	require.NoError(t, err)
	for _, m := range []*odm_model.Material{m1, m2} {
		_, err := db.GetEngine(ctx).Insert(&odm_model.BOM{ProductVersionID: env.Version.ID, MaterialID: m.ID, Quantity: "1", Unit: "个"})
		require.NoError(t, err)
	}
	s1 := materialSupplierForTest(t, "BS1")
	s2 := materialSupplierForTest(t, "BS2")
	entries := []MaterialInquiryInput{{MaterialID: m1.ID, Subject: "批量询价", SupplierIDs: []int64{s1.ID}}, {MaterialID: m2.ID, Subject: "批量询价", SupplierIDs: []int64{s2.ID}}}
	inquiries, err := CreateProductMaterialInquiries(ctx, env.Doer, env.Product.ID, env.Version.ID, entries, nil)
	require.NoError(t, err)
	require.Len(t, inquiries, 2)
	for i, inquiry := range inquiries {
		saved, err := GetMaterialInquiry(ctx, env.Doer, inquiry.ID)
		require.NoError(t, err)
		require.Equal(t, entries[i].MaterialID, saved.MaterialID)
		require.Equal(t, entries[i].SupplierIDs[0], saved.Quotes[0].SupplierID)
	}
	_, err = CreateProductMaterialInquiries(ctx, env.Doer, env.Product.ID, env.Version.ID, []MaterialInquiryInput{{MaterialID: outside.ID, Subject: "越界", SupplierIDs: []int64{s1.ID}}}, nil)
	require.Error(t, err)
	_, err = CreateProductMaterialInquiries(ctx, &user_model.User{ID: 999999}, env.Product.ID, env.Version.ID, entries, nil)
	require.Error(t, err)
}

func TestMaterialInquirySQLAssertions(t *testing.T) {
	doer, _, _ := requirementTestEnv(t)
	ctx := t.Context()
	input := materialInputForTest(t, "SQL-RFQ")
	m, err := SaveMaterialRecord(ctx, doer, 0, input, nil, requirementTestFiles(t, "sql.pdf"), nil)
	require.NoError(t, err)
	data, err := os.ReadFile(filepath.Join(setting.GetGiteaTestSourceRoot(), "docs/colaflow/演示闭环跟进与测试包/sql/sqlite/11_material_inquiry_checks.sql"))
	require.NoError(t, err)
	var sqlLines []string
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			sqlLines = append(sqlLines, line)
		}
	}
	queries := strings.Split(strings.Join(sqlLines, "\n"), ";")
	check := func() map[string]string {
		result := map[string]string{}
		for _, query := range queries {
			if strings.TrimSpace(query) == "" {
				continue
			}
			rows, err := db.GetEngine(ctx).Query(query)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			result[string(rows[0]["check_id"])] = string(rows[0]["result"])
		}
		return result
	}
	for key, result := range check() {
		require.Equal(t, "PASS_DB", result, key)
	}
	_, err = db.GetEngine(ctx).ID(m.ID).Cols("inquiry_status").Update(&odm_model.Material{InquiryStatus: "invalid"})
	require.NoError(t, err)
	_, err = db.GetEngine(ctx).Insert(&odm_model.MaterialInquiry{InquiryCode: "ORPHAN", MaterialID: 999999, Subject: "孤立询价", Status: "processing"})
	require.NoError(t, err)
	_, err = db.GetEngine(ctx).Insert(&odm_model.MaterialInquirySupplier{InquiryID: 999999, SupplierID: 999999, Price: "0"})
	require.NoError(t, err)
	_, err = db.GetEngine(ctx).Insert(&odm_model.MaterialAttachment{MaterialID: 999999, UUID: "bad", Kind: "file", Size: -1})
	require.NoError(t, err)
	result := check()
	for _, key := range []string{"RFQ-STATUS", "RFQ-MATERIAL", "RFQ-SUPPLIER", "RFQ-FILES"} {
		require.Equal(t, "FAIL", result[key], key)
	}
}

func TestMaterialImages(t *testing.T) {
	doer, _, store := requirementTestEnv(t)
	setting.Attachment.AllowedTypes += ",.png"
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for i := range 2 {
		part, err := writer.CreateFormFile("images", fmt.Sprintf("image%d.png", i))
		require.NoError(t, err)
		require.NoError(t, png.Encode(part, image.NewRGBA(image.Rect(0, 0, 1, 1))))
	}
	require.NoError(t, writer.Close())
	req := httptest.NewRequest("POST", "/", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	require.NoError(t, req.ParseMultipartForm(8<<20))
	t.Cleanup(func() { _ = req.MultipartForm.RemoveAll() })
	input := materialInputForTest(t, "IMAGES")
	m, err := SaveMaterialRecord(t.Context(), doer, 0, input, req.MultipartForm.File["images"], requirementTestFiles(t, "brief.pdf"), nil)
	require.NoError(t, err)
	files, err := ListMaterialFiles(t.Context(), m.ID, 0, 0)
	require.NoError(t, err)
	require.Len(t, files, 3)
	require.Equal(t, "image", files[0].Kind)
	require.Equal(t, "image/png", files[0].MIME)
	require.Len(t, store.objects, 3)
	_, err = SaveMaterialRecord(t.Context(), doer, m.ID, input, nil, requirementTestFiles(t, "extra.pdf"), nil)
	require.Error(t, err)
	require.Len(t, store.objects, 3)
	_, err = SaveMaterialRecord(t.Context(), doer, m.ID, input, requirementTestFiles(t, "fake.png"), nil, nil)
	require.Error(t, err, "text cannot become an inline image by extension")
	_, err = SaveMaterialRecord(t.Context(), doer, m.ID, input, nil, nil, []int64{files[0].ID})
	require.NoError(t, err)
	require.Len(t, store.objects, 2)
}
