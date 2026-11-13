// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package integration

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	schema "gitea.dev/modules/biz/composition"
	"gitea.dev/modules/git"
	"gitea.dev/services/biz/access"
	composition_service "gitea.dev/services/biz/composition"
	"gitea.dev/services/biz/material"
	"gitea.dev/services/biz/product"
	files_service "gitea.dev/services/repository/files"
	"gitea.dev/tests"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBizWorkbench(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	MakeRequest(t, NewRequest(t, "GET", "/-/biz"), http.StatusSeeOther)
	session := loginUser(t, "user4")
	resp := session.MakeRequest(t, NewRequest(t, "GET", "/-/biz"), http.StatusOK)
	doc := NewHTMLParser(t, resp.Body)
	assert.Equal(t, 1, doc.doc.Find(`a[href="/-/biz/org3"]`).Length())
	session.MakeRequest(t, NewRequest(t, "GET", "/-/biz/org3"), http.StatusOK)
	session.MakeRequest(t, NewRequest(t, "GET", "/-/biz/user2"), http.StatusNotFound)
	session.MakeRequest(t, NewRequest(t, "GET", "/-/biz/org6"), http.StatusNotFound)
}

func TestBizMaterial(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	session := loginUser(t, "user2")
	base := "/-/biz/org3/materials"
	session.MakeRequest(t, NewRequest(t, "GET", base+"/new"), http.StatusOK)
	fields := map[string]string{"code": "cap-test", "name": "<script>material</script>", "unit": "PCS"}
	req := NewRequestWithValues(t, "POST", base+"/new", fields)
	req.Header.Set("Origin", "https://untrusted.example")
	session.MakeRequest(t, req, http.StatusForbidden)
	session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/new", fields), http.StatusSeeOther)
	m := unittest.AssertExistsAndLoadBean(t, &biz.Material{OrgID: 3, Code: "CAP-TEST"})
	require.Equal(t, int64(1), m.Version)
	session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/new", fields), http.StatusConflict)
	resp := session.MakeRequest(t, NewRequest(t, "GET", base), http.StatusOK)
	doc := NewHTMLParser(t, resp.Body)
	assert.Zero(t, doc.doc.Find("tbody script").Length())
	assert.Contains(t, doc.doc.Find("tbody").Text(), "<script>material</script>")
	optionsURL := "/-/biz/org3/material-options?q=CAP-TEST"
	resp = session.MakeRequest(t, NewRequest(t, "GET", optionsURL), http.StatusOK)
	assert.Contains(t, resp.Body.String(), `"CAP-TEST"`)
	assert.NotContains(t, resp.Body.String(), `"notes"`)
	editURL := fmt.Sprintf("%s/%d", base, m.ID)
	session.MakeRequest(t, NewRequest(t, "GET", editURL), http.StatusOK)
	update := map[string]string{"name": "cap", "unit": "PCS", "version": "1", "disabled": "true", "code": "UNTRUSTED-RENAME"}
	session.MakeRequest(t, NewRequestWithValues(t, "POST", editURL, update), http.StatusSeeOther)
	session.MakeRequest(t, NewRequestWithValues(t, "POST", editURL, update), http.StatusConflict)
	m = unittest.AssertExistsAndLoadBean(t, &biz.Material{ID: m.ID})
	assert.Equal(t, "CAP-TEST", m.Code)
	assert.True(t, m.Disabled)
	resp = session.MakeRequest(t, NewRequest(t, "GET", optionsURL), http.StatusOK)
	assert.NotContains(t, resp.Body.String(), `"CAP-TEST"`)
	member := loginUser(t, "user4")
	member.MakeRequest(t, NewRequest(t, "GET", base), http.StatusOK)
	member.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/new", fields), http.StatusForbidden)
	other := loginUser(t, "user5")
	other.MakeRequest(t, NewRequest(t, "GET", base), http.StatusNotFound)
}

func TestBizSOPs(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	session := loginUser(t, "user2")
	resp := session.MakeRequest(t, NewRequest(t, "GET", "/-/biz/org3/sops"), http.StatusOK)
	assert.Contains(t, resp.Body.String(), "全新产品开发")
	assert.Contains(t, resp.Body.String(), "已有产品定制调整")
	unittest.AssertNotExistsBean(t, &biz.IssueType{OrgID: 3})
	edit := "/-/biz/org3/issue-types/RELEASE"
	session.MakeRequest(t, NewRequest(t, "GET", edit), http.StatusOK)
	fields := map[string]string{"name": "发布确认", "version": "0", "template_path": ".gitea/ISSUE_TEMPLATE/release.yaml", "default_description": "明确版本依据"}
	session.MakeRequest(t, NewRequestWithValues(t, "POST", edit, fields), http.StatusSeeOther)
	saved := unittest.AssertExistsAndLoadBean(t, &biz.IssueType{OrgID: 3, Code: "RELEASE"})
	assert.Equal(t, "发布确认", saved.Name)
	assert.EqualValues(t, 1, saved.Version)
	session.MakeRequest(t, NewRequestWithValues(t, "POST", edit, fields), http.StatusConflict)
	fields["version"] = "1"
	fields["template_path"] = ".gitea/ISSUE_TEMPLATE/../../app.ini"
	session.MakeRequest(t, NewRequestWithValues(t, "POST", edit, fields), http.StatusUnprocessableEntity)
	member := loginUser(t, "user4")
	member.MakeRequest(t, NewRequest(t, "GET", "/-/biz/org3/sops"), http.StatusOK)
	member.MakeRequest(t, NewRequestWithValues(t, "POST", edit, fields), http.StatusForbidden)
	member.MakeRequest(t, NewRequest(t, "GET", "/-/biz/org6/sops"), http.StatusNotFound)
}

func TestBizProducts(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	base := "/-/biz/org3/products"
	MakeRequest(t, NewRequest(t, "GET", base), http.StatusSeeOther)
	session := loginUser(t, "user2")
	resp := session.MakeRequest(t, NewRequest(t, "GET", base), http.StatusOK)
	assert.Contains(t, resp.Body.String(), "No matching products")
	session.MakeRequest(t, NewRequest(t, "GET", base+"/register"), http.StatusOK)
	fields := map[string]string{"repo_id": "3", "code": "LIP-TEST", "name": "<script>lipstick</script>", "owner_id": "2", "category": "color"}
	req := NewRequestWithValues(t, "POST", base+"/register", fields)
	req.Header.Set("Origin", "https://untrusted.example")
	session.MakeRequest(t, req, http.StatusForbidden)
	session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/register", fields), http.StatusSeeOther)
	p := unittest.AssertExistsAndLoadBean(t, &biz.Product{OrgID: 3, RepoID: 3})
	session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/register", fields), http.StatusConflict)
	for _, view := range []string{"cards", "table"} {
		resp = session.MakeRequest(t, NewRequest(t, "GET", base+"?q=LIP-TEST&view="+view), http.StatusOK)
		doc := NewHTMLParser(t, resp.Body)
		assert.Zero(t, doc.doc.Find("main script, article script, tbody script").Length())
		assert.Contains(t, doc.doc.Find("article, tbody").Text(), "<script>lipstick</script>")
		assert.Contains(t, doc.doc.Find(`a[href*="view=table"]`).AttrOr("href", ""), "q=LIP-TEST")
		assert.Contains(t, doc.doc.Find(`a[href*="view=cards"]`).AttrOr("href", ""), "q=LIP-TEST")
	}
	detail := fmt.Sprintf("%s/%d", base, p.ID)
	session.MakeRequest(t, NewRequest(t, "GET", detail), http.StatusOK)
	session.MakeRequest(t, NewRequest(t, "GET", detail+"/edit"), http.StatusOK)
	fields["version"], fields["name"], fields["code"] = "1", "New name", "FORGED-CODE"
	session.MakeRequest(t, NewRequestWithValues(t, "POST", detail+"/edit", fields), http.StatusSeeOther)
	session.MakeRequest(t, NewRequestWithValues(t, "POST", detail+"/edit", fields), http.StatusConflict)
	saved := unittest.AssertExistsAndLoadBean(t, &biz.Product{ID: p.ID})
	assert.Equal(t, "LIP-TEST", saved.Code)
	assert.Equal(t, "New name", saved.Name)
	member := loginUser(t, "user4")
	member.MakeRequest(t, NewRequest(t, "GET", base), http.StatusOK)
	member.MakeRequest(t, NewRequest(t, "GET", detail), http.StatusOK)
	member.MakeRequest(t, NewRequest(t, "GET", detail+"/edit"), http.StatusForbidden)
	member.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/register", fields), http.StatusForbidden)
	other := loginUser(t, "user5")
	other.MakeRequest(t, NewRequest(t, "GET", detail), http.StatusNotFound)
	session.MakeRequest(t, NewRequest(t, "GET", "/-/biz/org6/products/"+strconv.FormatInt(p.ID, 10)), http.StatusNotFound)
}

func TestBizProductInitialization(t *testing.T) {
	onGiteaRun(t, func(t *testing.T, _ *url.URL) {
		ctx := t.Context()
		session := loginUser(t, "user2")
		base := "/-/biz/org3/products"
		session.MakeRequest(t, NewRequest(t, "GET", base+"/new"), http.StatusOK)
		requestID := uuid.NewString()
		fields := map[string]string{"request_id": requestID, "code": "NEW-LIP", "name": "标准口红", "category": "彩妆"}
		session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/new", fields), http.StatusSeeOther)
		op := unittest.AssertExistsAndLoadBean(t, &biz.ProductInitialization{OrgID: 3, RequestID: requestID})
		require.Equal(t, "READY", op.Stage)
		require.NotEmpty(t, op.InitSHA)
		p := unittest.AssertExistsAndLoadBean(t, &biz.Product{ID: op.ProductID})
		assert.Equal(t, op.RepoID, p.RepoID)
		repo := unittest.AssertExistsAndLoadBean(t, &repo_model.Repository{ID: p.RepoID})
		assert.True(t, repo.IsPrivate)
		assert.False(t, repo.IsEmpty)
		gitRepo, err := git.OpenRepository(ctx, repo)
		require.NoError(t, err)
		defer gitRepo.Close()
		commit, err := gitRepo.GetBranchCommit(ctx, "main")
		require.NoError(t, err)
		assert.Equal(t, 0, commit.ParentCount(), "all standard files are created in one initial commit")
		assert.Equal(t, op.InitSHA, commit.ID.String())
		metadata, err := commit.GetFileContent(ctx, gitRepo, "product.yaml", 4096)
		require.NoError(t, err)
		assert.Contains(t, metadata, "NEW-LIP")
		assert.Contains(t, metadata, "标准口红")
		bom, err := commit.GetFileContent(ctx, gitRepo, "bom.csv", 4096)
		require.NoError(t, err)
		assert.Equal(t, product.BOMHeader, bom)
		_, err = commit.GetTreeEntryByPath(ctx, gitRepo, "docs/.gitkeep")
		require.NoError(t, err)
		rule, err := git_model.GetProtectedBranchRuleByName(ctx, repo.ID, "main")
		require.NoError(t, err)
		require.NotNil(t, rule)
		assert.False(t, rule.CanPush)
		assert.False(t, rule.CanForcePush)
		assert.False(t, rule.CanDelete)
		assert.True(t, rule.BlockAdminMergeOverride)
		assert.EqualValues(t, 1, rule.RequiredApprovals)
		assert.Contains(t, rule.ApprovalsWhitelistUserIDs, int64(2))
		session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/new", fields), http.StatusSeeOther)
		unittest.AssertCount(t, &biz.Product{Code: "NEW-LIP"}, 1)
		owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
		scope, err := access.New(ctx, owner, 3)
		require.NoError(t, err)
		// Simulate interruption after the Git write, before recording its result.
		op.Stage, op.InitSHA, op.ProductID, op.Failed = "FILES", "", 0, true
		_, err = db.GetEngine(ctx).Where("id = ?", op.ID).Cols("stage", "init_sha", "product_id", "failed").Update(op)
		require.NoError(t, err)
		recovered, err := product.RetryInitialization(ctx, scope, requestID)
		require.NoError(t, err)
		assert.Equal(t, "READY", recovered.Stage)
		assert.False(t, recovered.Failed)
		assert.Equal(t, p.ID, recovered.ProductID)
		assert.Equal(t, commit.ID.String(), recovered.InitSHA)
		unittest.AssertCount(t, &biz.Product{Code: "NEW-LIP"}, 1)
		// Simulate interruption after native creation, before its repository ID was recorded.
		op.Stage, op.RepoID, op.InitSHA, op.ProductID = "REPOSITORY", 0, "", 0
		_, err = db.GetEngine(ctx).Where("id = ?", op.ID).Cols("stage", "repo_id", "init_sha", "product_id").Update(op)
		require.NoError(t, err)
		recovered, err = product.RetryInitialization(ctx, scope, requestID)
		require.NoError(t, err)
		assert.Equal(t, p.RepoID, recovered.RepoID)
		assert.Equal(t, p.ID, recovered.ProductID)
		_, err = files_service.ChangeRepoFiles(ctx, repo, owner, &files_service.ChangeRepoFilesOptions{OldBranch: "main", NewBranch: "main", Files: []*files_service.ChangeRepoFile{{Operation: "update", TreePath: "README.md", ContentReader: strings.NewReader("unapproved")}}, Message: "unapproved direct write"})
		require.Error(t, err)
		assert.True(t, files_service.IsErrUserCannotCommit(err))
		fields["name"] = "changed request"
		session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/new", fields), http.StatusConflict)
		member := loginUser(t, "user4")
		member.MakeRequest(t, NewRequest(t, "GET", base+"/new"), http.StatusForbidden)
		member.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/initializations/"+requestID+"/retry", nil), http.StatusForbidden)
		session.MakeRequest(t, NewRequestWithValues(t, "POST", "/-/biz/org6/products/initializations/"+requestID+"/retry", nil), http.StatusNotFound)
		rule.CanPush = true
		_, err = db.GetEngine(ctx).Where("id = ?", rule.ID).Cols("config").Update(rule)
		require.NoError(t, err)
		_, err = files_service.ChangeRepoFiles(ctx, repo, owner, &files_service.ChangeRepoFilesOptions{OldBranch: "main", NewBranch: "main", Files: []*files_service.ChangeRepoFile{{Operation: "update", TreePath: "README.md", ContentReader: strings.NewReader("human-edited content\n")}}, Message: "simulate a manually changed initialization"})
		require.NoError(t, err)
		op.Stage, op.InitSHA, op.ProductID = "FILES", "", 0
		_, err = db.GetEngine(ctx).Where("id = ?", op.ID).Cols("stage", "init_sha", "product_id").Update(op)
		require.NoError(t, err)
		_, err = product.RetryInitialization(ctx, scope, requestID)
		require.ErrorIs(t, err, product.ErrInitializationChanged)
		changed, err := gitRepo.GetBranchCommit(ctx, "main")
		require.NoError(t, err)
		content, err := changed.GetFileContent(ctx, gitRepo, "README.md", 4096)
		require.NoError(t, err)
		assert.Equal(t, "human-edited content\n", content)
		pending := unittest.AssertExistsAndLoadBean(t, &biz.ProductInitialization{ID: op.ID})
		assert.True(t, pending.Failed)
		assert.Equal(t, "initialization_changed", pending.FailureCode)
	})
}

func TestBizComposition(t *testing.T) {
	onGiteaRun(t, func(t *testing.T, _ *url.URL) {
		ctx := t.Context()
		owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
		scope, err := access.New(ctx, owner, 3)
		require.NoError(t, err)
		op, err := product.Initialize(ctx, scope, product.InitializeOptions{Fields: product.Fields{Name: "Composition product", OwnerID: 2}, Code: "COMPOSITION", RequestID: uuid.NewString()})
		require.NoError(t, err)
		_, err = material.Create(ctx, scope, "CAP", material.Fields{Name: "Current name", Unit: "pcs"}, uuid.NewString())
		require.NoError(t, err)
		session := loginUser(t, "user2")
		base := fmt.Sprintf("/-/biz/org3/products/%d/composition", op.ProductID)
		session.MakeRequest(t, NewRequest(t, "GET", base), http.StatusOK)
		content := schema.Header + "L1,CAP,<script>snapshot</script>,,01.000,pcs,note\n"
		fields := map[string]string{"sha": op.InitSHA, "source": "csv", "content": content, "view": "table"}
		resp := session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/preview", fields), http.StatusOK)
		doc := NewHTMLParser(t, resp.Body)
		assert.Equal(t, "L1", doc.doc.Find(`input[name="line_id"]`).AttrOr("value", ""))
		assert.Equal(t, "1", doc.doc.Find(`input[name="quantity"]`).AttrOr("value", ""))
		assert.Equal(t, "<script>snapshot</script>", doc.doc.Find(`input[name="material_name"]`).AttrOr("value", ""))
		assert.Zero(t, doc.doc.Find("tbody script, pre script").Length())
		assert.Contains(t, doc.doc.Find("pre").Text(), "新增物料 CAP")
		fields = map[string]string{"sha": op.InitSHA, "source": "table", "view": "csv", "line_id": "L1", "material_code": "CAP", "material_name": "<script>snapshot</script>", "specification": "", "quantity": "1", "unit": "pcs", "note": "note"}
		resp = session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/preview", fields), http.StatusOK)
		doc = NewHTMLParser(t, resp.Body)
		expected := schema.Header + "L1,CAP,<script>snapshot</script>,,1,pcs,note\n"
		assert.Equal(t, expected, doc.doc.Find("textarea").Text())
		snapshot, err := composition_service.Read(ctx, scope, op.ProductID, "")
		require.NoError(t, err)
		assert.Equal(t, op.InitSHA, snapshot.SHA)
		assert.Empty(t, snapshot.Rows, "preview never writes the repository")
		fields = map[string]string{"sha": op.InitSHA, "source": "csv", "view": "table", "content": strings.Replace(expected, "note\n", "unknown\n", 1)}
		session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/preview", fields), http.StatusUnprocessableEntity)
		_, repo, err := product.Get(ctx, scope, op.ProductID)
		require.NoError(t, err)
		result, err := files_service.ChangeRepoFiles(ctx, repo, owner, &files_service.ChangeRepoFilesOptions{OldBranch: "main", NewBranch: "snapshot-test", Files: []*files_service.ChangeRepoFile{{Operation: "update", TreePath: "bom.csv", ContentReader: strings.NewReader(expected)}}, Message: "test historical snapshot"})
		require.NoError(t, err)
		_, err = db.GetEngine(ctx).Where("org_id = ? AND code = ?", 3, "CAP").Cols("name", "unit", "disabled").Update(&biz.Material{Name: "Later master name", Unit: "kg", Disabled: true})
		require.NoError(t, err)
		snapshot, err = composition_service.Read(ctx, scope, op.ProductID, result.Commit.SHA)
		require.NoError(t, err)
		require.Len(t, snapshot.Rows, 1)
		assert.Equal(t, "<script>snapshot</script>", snapshot.Rows[0].MaterialName)
		assert.Equal(t, "pcs", snapshot.Rows[0].Unit)
		preview, err := composition_service.FromRows(ctx, scope, snapshot.Rows, snapshot.Rows)
		require.NoError(t, err)
		require.Len(t, preview.Warnings, 1)
		session.MakeRequest(t, NewRequest(t, "GET", base+"?ref="+result.Commit.SHA+"&view=csv"), http.StatusOK)
		member := loginUser(t, "user4")
		member.MakeRequest(t, NewRequest(t, "GET", base), http.StatusNotFound)
		session.MakeRequest(t, NewRequest(t, "GET", fmt.Sprintf("/-/biz/org6/products/%d/composition", op.ProductID)), http.StatusNotFound)
	})
}
