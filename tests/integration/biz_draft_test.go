// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package integration

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	"gitea.dev/models/perm"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	schema "gitea.dev/modules/biz/composition"
	"gitea.dev/modules/git"
	"gitea.dev/services/biz/access"
	"gitea.dev/services/biz/draft"
	"gitea.dev/services/biz/material"
	"gitea.dev/services/biz/product"
	repo_service "gitea.dev/services/repository"
	files_service "gitea.dev/services/repository/files"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type bizRaceReader struct {
	reader *strings.Reader
	once   sync.Once
	run    func()
}

func (r *bizRaceReader) Read(p []byte) (int, error) { r.once.Do(r.run); return r.reader.Read(p) }

func (r *bizRaceReader) Seek(offset int64, whence int) (int64, error) {
	return r.reader.Seek(offset, whence)
}

func TestBizDraft(t *testing.T) {
	onGiteaRun(t, func(t *testing.T, _ *url.URL) {
		ctx := t.Context()
		owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
		scope, err := access.New(ctx, owner, 3)
		require.NoError(t, err)
		op, err := product.Initialize(ctx, scope, product.InitializeOptions{Fields: product.Fields{Name: "Draft product", OwnerID: 2}, Code: "DRAFT", RequestID: uuid.NewString()})
		require.NoError(t, err)
		_, err = material.Create(ctx, scope, "CAP", material.Fields{Name: "Cap", Unit: "pcs"}, uuid.NewString())
		require.NoError(t, err)
		request := uuid.NewString()
		d, err := draft.Create(ctx, scope, op.ProductID, "方案A", op.InitSHA, request)
		require.NoError(t, err)
		require.True(t, d.Ready)
		repeated, err := draft.Create(ctx, scope, op.ProductID, "方案A", op.InitSHA, request)
		require.NoError(t, err)
		assert.Equal(t, d.ID, repeated.ID)
		_, err = draft.Create(ctx, scope, op.ProductID, "changed", op.InitSHA, request)
		require.ErrorIs(t, err, draft.ErrConflict)
		_, repo, err := product.Get(ctx, scope, op.ProductID)
		require.NoError(t, err)
		gitRepo, err := git.OpenRepository(ctx, repo)
		require.NoError(t, err)
		defer gitRepo.Close()
		head, err := gitRepo.GetBranchCommitID(ctx, d.Name)
		require.NoError(t, err)
		assert.Equal(t, op.InitSHA, head)
		options := draft.SaveOptions{ProductID: op.ProductID, DraftID: d.ID, ExpectedSHA: head, RequestID: uuid.NewString(), Reason: "客户要求增加瓶盖", CSV: schema.Header + "L1,CAP,Cap,,1,pcs,\n"}
		missingReason := options
		missingReason.Reason = ""
		_, err = draft.Save(ctx, scope, missingReason)
		require.ErrorIs(t, err, draft.ErrInvalid)
		result, err := draft.Save(ctx, scope, options)
		require.NoError(t, err)
		assert.NotEqual(t, head, result.SHA)
		commit, err := gitRepo.GetCommit(ctx, result.SHA)
		require.NoError(t, err)
		assert.Equal(t, head, commit.Parents[0].String())
		assert.Equal(t, owner.GitName(), commit.Author.Name)
		assert.Equal(t, owner.GetEmail(), commit.Author.Email)
		assert.Contains(t, commit.MessageRaw, "新增物料 CAP")
		assert.Contains(t, commit.MessageRaw, options.Reason)
		assert.Contains(t, commit.MessageRaw, options.RequestID)
		mainHead, err := gitRepo.GetBranchCommitID(ctx, "main")
		require.NoError(t, err)
		assert.Equal(t, op.InitSHA, mainHead)
		again, err := draft.Save(ctx, scope, options)
		require.NoError(t, err)
		assert.Equal(t, result.SHA, again.SHA)
		intent := unittest.AssertExistsAndLoadBean(t, &biz.DraftSave{RequestID: options.RequestID})
		intent.Applied, intent.NewSHA = false, ""
		_, err = db.GetEngine(ctx).Where("id = ?", intent.ID).Cols("applied", "new_sha").Update(intent)
		require.NoError(t, err)
		recovered, err := draft.Save(ctx, scope, options)
		require.NoError(t, err)
		assert.Equal(t, result.SHA, recovered.SHA, "published Git commit is recovered without a duplicate write")
		noop := options
		noop.ExpectedSHA = result.SHA
		noop.RequestID = uuid.NewString()
		noop.Reason = ""
		noChange, err := draft.Save(ctx, scope, noop)
		require.NoError(t, err)
		assert.True(t, noChange.NoChanges)
		assert.Equal(t, result.SHA, noChange.SHA)
		member := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 4})
		require.NoError(t, repo_service.AddOrUpdateCollaborator(ctx, repo, member, perm.AccessModeWrite))
		memberScope, err := access.New(ctx, member, 3)
		require.NoError(t, err)
		stale := options
		stale.RequestID = uuid.NewString()
		stale.CSV = schema.Header + "L1,CAP,Cap,,2,pcs,\n"
		_, err = draft.Save(ctx, memberScope, stale)
		require.ErrorIs(t, err, draft.ErrConflict)
		fresh := stale
		fresh.ExpectedSHA = result.SHA
		fresh.RequestID = uuid.NewString()
		fresh.Reason = "调整数量"
		second, err := draft.Save(ctx, memberScope, fresh)
		require.NoError(t, err)
		secondCommit, err := gitRepo.GetCommit(ctx, second.SHA)
		require.NoError(t, err)
		assert.Equal(t, member.GitName(), secondCommit.Author.Name)
		_, err = draft.Save(ctx, scope, fresh)
		require.ErrorIs(t, err, draft.ErrConflict, "request cannot be reused under another actor")
		current := second.SHA
		_, err = files_service.ChangeRepoFiles(ctx, repo, owner, &files_service.ChangeRepoFilesOptions{OldBranch: d.Name, NewBranch: d.Name, Message: "unrelated change", Files: []*files_service.ChangeRepoFile{{Operation: "update", TreePath: "README.md", ContentReader: strings.NewReader("new readme\n")}}})
		require.NoError(t, err)
		stale = fresh
		stale.ExpectedSHA = current
		stale.RequestID = uuid.NewString()
		stale.CSV = schema.Header + "L1,CAP,Cap,,3,pcs,\n"
		_, err = draft.Save(ctx, memberScope, stale)
		require.ErrorIs(t, err, draft.ErrConflict, "unchanged BOM does not permit a stale branch head")
		current, err = gitRepo.GetBranchCommitID(ctx, d.Name)
		require.NoError(t, err)
		var intervening string
		racing := &bizRaceReader{reader: strings.NewReader(schema.Header + "L1,CAP,Cap,,4,pcs,\n"), run: func() {
			r, err := files_service.ChangeRepoFiles(ctx, repo, owner, &files_service.ChangeRepoFilesOptions{OldBranch: d.Name, NewBranch: d.Name, Message: "concurrent unrelated change", Files: []*files_service.ChangeRepoFile{{Operation: "update", TreePath: "README.md", ContentReader: strings.NewReader("concurrent readme\n")}}})
			require.NoError(t, err)
			intervening = r.Commit.SHA
		}}
		_, err = files_service.ChangeRepoFiles(ctx, repo, owner, &files_service.ChangeRepoFilesOptions{OldBranch: d.Name, NewBranch: d.Name, LastCommitID: current, StrictHeadCommitID: current, Message: "must lose final race", Files: []*files_service.ChangeRepoFile{{Operation: "update", TreePath: "bom.csv", ContentReader: racing}}})
		require.Error(t, err)
		assert.True(t, git.IsErrPushOutOfDate(err) || git.IsErrPushRejected(err))
		finalHead, err := gitRepo.GetBranchCommitID(ctx, d.Name)
		require.NoError(t, err)
		assert.Equal(t, intervening, finalHead)
		_, err = db.GetEngine(ctx).Where("id = ?", d.ID).Cols("name").Update(&biz.Draft{Name: "main"})
		require.NoError(t, err)
		_, err = draft.Save(ctx, scope, options)
		require.ErrorIs(t, err, access.ErrDenied)
	})
}

func TestBizDraftPages(t *testing.T) {
	onGiteaRun(t, func(t *testing.T, _ *url.URL) {
		ctx := t.Context()
		owner := unittest.AssertExistsAndLoadBean(t, &user_model.User{ID: 2})
		scope, err := access.New(ctx, owner, 3)
		require.NoError(t, err)
		op, err := product.Initialize(ctx, scope, product.InitializeOptions{Fields: product.Fields{Name: "Page product", OwnerID: 2}, Code: "PAGE", RequestID: uuid.NewString()})
		require.NoError(t, err)
		_, err = material.Create(ctx, scope, "CAP", material.Fields{Name: "Cap", Unit: "pcs"}, uuid.NewString())
		require.NoError(t, err)
		session := loginUser(t, "user2")
		base := "/-/biz/org3/products/" + strconv.FormatInt(op.ProductID, 10)
		session.MakeRequest(t, NewRequest(t, "GET", base+"/drafts/new"), http.StatusOK)
		requestID := uuid.NewString()
		fields := map[string]string{"title": "试验方案", "base_sha": op.InitSHA, "request_id": requestID}
		session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/drafts/new", fields), http.StatusSeeOther)
		d := unittest.AssertExistsAndLoadBean(t, &biz.Draft{RequestID: requestID})
		fields = map[string]string{"sha": op.InitSHA, "source": "csv", "view": "csv", "draft": strconv.FormatInt(d.ID, 10), "content": schema.Header + "L1,CAP,Cap,,1,pcs,\n"}
		resp := session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/composition/preview", fields), http.StatusOK)
		doc := NewHTMLParser(t, resp.Body)
		saveRequest := doc.doc.Find(`input[name="save_request"]`).AttrOr("value", "")
		require.NotEmpty(t, saveRequest)
		fields["save_request"], fields["reason"], fields["action"] = saveRequest, "试验验证需求", "save"
		session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/composition/preview", fields), http.StatusSeeOther)
		session.MakeRequest(t, NewRequest(t, "GET", base+"/composition?draft="+strconv.FormatInt(d.ID, 10)), http.StatusOK)
		fields["save_request"] = uuid.NewString()
		session.MakeRequest(t, NewRequestWithValues(t, "POST", base+"/composition/preview", fields), http.StatusConflict)
	})
}
