// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package draft

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	"gitea.dev/models/perm"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unit"
	schema "gitea.dev/modules/biz/composition"
	"gitea.dev/modules/git"
	"gitea.dev/modules/git/gitcmd"
	"gitea.dev/modules/globallock"
	"gitea.dev/modules/util"
	"gitea.dev/services/biz/access"
	composition_service "gitea.dev/services/biz/composition"
	"gitea.dev/services/biz/product"
	repo_service "gitea.dev/services/repository"
	files_service "gitea.dev/services/repository/files"

	"github.com/google/uuid"
	"xorm.io/builder"
)

var (
	ErrInvalid  = errors.New("invalid work branch request")
	ErrConflict = errors.New("work branch changed; reload and preview again")
	ErrNotFound = util.NewNotExistErrorf("work branch is not accessible")
)

func validRequest(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u != uuid.Nil && u.String() == id
}

func Get(ctx context.Context, scope *access.Context, productID, id int64, write bool) (*biz.Draft, *repo_model.Repository, error) {
	_, repo, err := product.Get(ctx, scope, productID)
	if err != nil {
		return nil, nil, err
	}
	if write {
		if _, err := scope.RequireRepository(ctx, repo.ID, unit.TypeCode, perm.AccessModeWrite); err != nil {
			return nil, nil, err
		}
	}
	d, found, err := db.Get[biz.Draft](ctx, builder.Eq{"id": id, "org_id": scope.OrganizationID(), "repo_id": repo.ID})
	if err != nil {
		return nil, nil, err
	}
	if !found {
		return nil, nil, ErrNotFound
	}
	return d, repo, nil
}

func List(ctx context.Context, scope *access.Context, productID int64) ([]*biz.Draft, error) {
	_, repo, err := product.Get(ctx, scope, productID)
	if err != nil {
		return nil, err
	}
	var drafts []*biz.Draft
	err = db.GetEngine(ctx).Where("org_id = ? AND repo_id = ?", scope.OrganizationID(), repo.ID).Desc("id").Find(&drafts)
	return drafts, err
}

func Create(ctx context.Context, scope *access.Context, productID int64, title, baseSHA, requestID string) (*biz.Draft, error) {
	_, repo, err := product.Get(ctx, scope, productID)
	if err != nil {
		return nil, err
	}
	if _, err := scope.RequireRepository(ctx, repo.ID, unit.TypeCode, perm.AccessModeWrite); err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if !validRequest(requestID) || title == "" || !utf8.ValidString(title) || utf8.RuneCountInString(title) > 128 || strings.ContainsFunc(title, unicode.IsControl) {
		return nil, ErrInvalid
	}
	if _, err := git.NewIDFromString(baseSHA); err != nil {
		return nil, ErrInvalid
	}
	if _, err := composition_service.Read(ctx, scope, productID, baseSHA); err != nil {
		return nil, err
	}
	release, err := globallock.Lock(ctx, fmt.Sprintf("biz_draft_create:%d", repo.ID))
	if err != nil {
		return nil, err
	}
	defer release()
	d, err := db.WithTx2(ctx, func(ctx context.Context) (*biz.Draft, error) {
		d, found, err := db.Get[biz.Draft](ctx, builder.Eq{"repo_id": repo.ID, "org_id": scope.OrganizationID(), "request_id": requestID})
		if err != nil {
			return nil, err
		}
		if found {
			if d.BaseSHA != baseSHA || d.Title != title {
				return nil, ErrConflict
			}
			return d, nil
		}
		d = &biz.Draft{OrgID: scope.OrganizationID(), RepoID: repo.ID, RequestID: requestID, Name: "work/" + requestID, Title: title, OwnerID: scope.Actor().ID, BaseSHA: baseSHA}
		if err := db.Insert(ctx, d); err != nil {
			return nil, err
		}
		if err := audit(ctx, scope, d, "draft.create", requestID, requestID); err != nil {
			return nil, err
		}
		return d, nil
	})
	if err != nil {
		return nil, err
	}
	if d.Ready {
		return d, nil
	}
	if err := requireWorkBranch(ctx, repo, d.Name); err != nil {
		return d, err
	}
	gitRepo, closer, err := git.RepositoryFromContextOrOpen(ctx, repo)
	if err != nil {
		return d, err
	}
	defer closer.Close()
	head, err := gitRepo.GetBranchCommitID(ctx, d.Name)
	if errors.Is(err, util.ErrNotExist) {
		err = repo_service.CreateNewBranchFromCommit(ctx, scope.Actor(), repo, gitRepo, baseSHA, d.Name)
	} else if err == nil && head != baseSHA {
		err = ErrConflict
	}
	if err != nil {
		return d, err
	}
	err = db.WithTx(ctx, func(ctx context.Context) error {
		d.Ready = true
		if _, err := db.GetEngine(ctx).Where("id = ? AND org_id = ?", d.ID, d.OrgID).Cols("ready").Update(d); err != nil {
			return err
		}
		return audit(ctx, scope, d, "draft.ready", requestID, requestID)
	})
	return d, err
}

func requireWorkBranch(ctx context.Context, repo *repo_model.Repository, name string) error {
	if name == repo.DefaultBranch || !strings.HasPrefix(name, "work/") || !git.IsValidRefPattern(git.BranchPrefix+name) {
		return access.ErrDenied
	}
	rule, err := git_model.GetFirstMatchProtectedBranchRule(ctx, repo.ID, name)
	if err != nil {
		return err
	}
	if rule != nil {
		return access.ErrDenied
	}
	return repo.MustNotBeArchived()
}

type SaveOptions struct {
	ProductID   int64
	DraftID     int64
	ExpectedSHA string
	RequestID   string
	Reason      string
	CSV         string
}

type Result struct {
	SHA       string
	NoChanges bool
}

func Save(ctx context.Context, scope *access.Context, options SaveOptions) (*Result, error) {
	d, repo, err := Get(ctx, scope, options.ProductID, options.DraftID, true)
	if err != nil {
		return nil, err
	}
	if !d.Ready {
		return nil, ErrConflict
	}
	if err := requireWorkBranch(ctx, repo, d.Name); err != nil {
		return nil, err
	}
	if !validRequest(options.RequestID) {
		return nil, ErrInvalid
	}
	if _, err := git.NewIDFromString(options.ExpectedSHA); err != nil {
		return nil, ErrInvalid
	}
	rows, err := schema.Parse([]byte(options.CSV))
	if err != nil {
		return nil, err
	}
	content, err := schema.Serialize(rows)
	if err != nil {
		return nil, err
	}
	contentHash := fmt.Sprintf("%x", sha256.Sum256(content))
	options.Reason = strings.TrimSpace(strings.ReplaceAll(options.Reason, "\r\n", "\n"))
	if !utf8.ValidString(options.Reason) || utf8.RuneCountInString(options.Reason) > 2048 || strings.ContainsFunc(options.Reason, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return nil, ErrInvalid
	}
	release, err := globallock.Lock(ctx, fmt.Sprintf("biz_draft_save:%d", d.ID))
	if err != nil {
		return nil, err
	}
	defer release()
	op, exists, err := db.Get[biz.DraftSave](ctx, builder.Eq{"org_id": scope.OrganizationID(), "request_id": options.RequestID})
	if err != nil {
		return nil, err
	}
	if exists && (op.DraftID != d.ID || op.RepoID != repo.ID || op.ActorID != scope.Actor().ID || op.ExpectedSHA != options.ExpectedSHA || op.ContentHash != contentHash || op.Reason != options.Reason) {
		return nil, ErrConflict
	}
	if exists && op.Applied {
		return &Result{SHA: op.NewSHA}, nil
	}
	gitRepo, closer, err := git.RepositoryFromContextOrOpen(ctx, repo)
	if err != nil {
		return nil, err
	}
	defer closer.Close()
	if exists {
		sha, err := findApplied(ctx, gitRepo, d, op)
		if err != nil {
			return nil, err
		}
		if sha != "" {
			if err := finishSave(ctx, scope, d, op, sha); err != nil {
				return nil, err
			}
			return &Result{SHA: sha}, nil
		}
	}
	head, err := gitRepo.GetBranchCommitID(ctx, d.Name)
	if err != nil {
		return nil, err
	}
	if head != options.ExpectedSHA {
		return nil, ErrConflict
	}
	baseline, err := composition_service.Read(ctx, scope, options.ProductID, head)
	if err != nil {
		return nil, err
	}
	preview, err := composition_service.FromRows(ctx, scope, baseline.Rows, rows)
	if err != nil {
		return nil, err
	}
	if len(preview.Changes) == 0 {
		return &Result{SHA: head, NoChanges: true}, nil
	}
	if options.Reason == "" {
		return nil, ErrInvalid
	}
	if !exists {
		op = &biz.DraftSave{OrgID: scope.OrganizationID(), RepoID: repo.ID, DraftID: d.ID, RequestID: options.RequestID, ActorID: scope.Actor().ID, ExpectedSHA: head, ContentHash: contentHash, Reason: options.Reason, Message: "更新产品组成\n\n" + preview.Summary + "\n变更原因：\n" + options.Reason + "\n\nCola-Operation: " + options.RequestID}
		if err := db.WithTx(ctx, func(ctx context.Context) error {
			if err := db.Insert(ctx, op); err != nil {
				return err
			}
			return audit(ctx, scope, d, "draft.save.request", op.RequestID, op.RequestID)
		}); err != nil {
			return nil, err
		}
	}
	response, err := files_service.ChangeRepoFiles(ctx, repo, scope.Actor(), &files_service.ChangeRepoFilesOptions{LastCommitID: head, StrictHeadCommitID: head, OldBranch: d.Name, NewBranch: d.Name, Message: op.Message, Files: []*files_service.ChangeRepoFile{{Operation: "update", TreePath: "bom.csv", SHA: baseline.BOMBlobSHA, ContentReader: strings.NewReader(preview.CSV)}}})
	if err != nil {
		if git.IsErrPushOutOfDate(err) || git.IsErrPushRejected(err) {
			return nil, ErrConflict
		}
		return nil, err
	}
	if err := finishSave(ctx, scope, d, op, response.Commit.SHA); err != nil {
		return nil, err
	}
	return &Result{SHA: response.Commit.SHA}, nil
}

func findApplied(ctx context.Context, gitRepo *git.Repository, d *biz.Draft, op *biz.DraftSave) (string, error) {
	output, _, err := gitcmd.NewCommand("log", "--format=%H", "--fixed-strings", "-n", "2").AddOptionValues("--grep", "Cola-Operation: "+op.RequestID).AddDynamicArguments(git.BranchPrefix + d.Name).AddDashesAndList().WithRepo(gitRepo).RunStdString(ctx)
	if err != nil {
		return "", err
	}
	for sha := range strings.FieldsSeq(output) {
		commit, err := gitRepo.GetCommit(ctx, sha)
		if err != nil {
			return "", err
		}
		if commit.ParentCount() != 1 || commit.Parents[0].String() != op.ExpectedSHA || strings.TrimSpace(commit.MessageRaw) != op.Message {
			continue
		}
		content, err := commit.GetFileContent(ctx, gitRepo, "bom.csv", schema.MaxBytes+1)
		if err != nil {
			return "", err
		}
		if fmt.Sprintf("%x", sha256.Sum256([]byte(content))) == op.ContentHash {
			return sha, nil
		}
	}
	return "", nil
}

func finishSave(ctx context.Context, scope *access.Context, d *biz.Draft, op *biz.DraftSave, sha string) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		op.NewSHA, op.Applied = sha, true
		n, err := db.GetEngine(ctx).Where("id = ? AND org_id = ? AND applied = ?", op.ID, op.OrgID, false).Cols("new_sha", "applied").Update(op)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrConflict
		}
		return audit(ctx, scope, d, "draft.save", sha, op.RequestID)
	})
}

func audit(ctx context.Context, scope *access.Context, d *biz.Draft, action, resource, requestID string) error {
	return biz.RecordOperation(ctx, &biz.OperationAudit{OrgID: d.OrgID, RepoID: d.RepoID, ActorID: scope.Actor().ID, Action: action, ResourceType: "draft", ResourceID: resource, RequestID: requestID, Outcome: "success"})
}
