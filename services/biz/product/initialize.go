// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package product

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	git_model "gitea.dev/models/git"
	"gitea.dev/models/organization"
	"gitea.dev/models/perm"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unit"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/git"
	"gitea.dev/modules/globallock"
	"gitea.dev/modules/log"
	"gitea.dev/modules/util"
	"gitea.dev/services/biz/access"
	repo_service "gitea.dev/services/repository"
	files_service "gitea.dev/services/repository/files"

	"github.com/google/uuid"
	"go.yaml.in/yaml/v4"
	"xorm.io/builder"
)

const BOMHeader = "line_id,material_code,material_name,specification,quantity,unit,note\n"

var ErrInitializationChanged = errors.New("initialization files or request changed; manual review required")

type InitializeOptions struct {
	Fields
	Code      string
	RequestID string
}

func Initialize(ctx context.Context, scope *access.Context, options InitializeOptions) (*biz.ProductInitialization, error) {
	if err := scope.RequireMasterData(ctx, true); err != nil {
		return nil, err
	}
	id, err := uuid.Parse(options.RequestID)
	if err != nil || id.String() != options.RequestID || id == uuid.Nil {
		return nil, ErrInvalid
	}
	options.Code = strings.ToUpper(strings.TrimSpace(options.Code))
	if !codePattern.MatchString(options.Code) {
		return nil, ErrInvalid
	}
	options.Fields, err = normalize(ctx, scope, options.Fields)
	if err != nil {
		return nil, err
	}
	release, err := globallock.Lock(ctx, fmt.Sprintf("biz_product_init:%d", scope.OrganizationID()))
	if err != nil {
		return nil, err
	}
	defer release()
	op, err := reserveInitialization(ctx, scope, options)
	if err != nil {
		return nil, err
	}
	return resumeInitialization(ctx, scope, op)
}

func reserveInitialization(ctx context.Context, scope *access.Context, options InitializeOptions) (*biz.ProductInitialization, error) {
	return db.WithTx2(ctx, func(ctx context.Context) (*biz.ProductInitialization, error) {
		op, exists, err := db.Get[biz.ProductInitialization](ctx, builder.Eq{"org_id": scope.OrganizationID(), "request_id": options.RequestID})
		if err != nil {
			return nil, err
		}
		if exists {
			if op.Code != options.Code || op.Name != options.Name || op.Category != options.Category || op.OwnerID != options.OwnerID {
				return nil, ErrInitializationChanged
			}
			return op, nil
		}
		duplicate, err := db.GetEngine(ctx).Where("org_id = ? AND code = ?", scope.OrganizationID(), options.Code).Exist(new(biz.Product))
		if err != nil {
			return nil, err
		}
		if !duplicate {
			duplicate, err = db.GetEngine(ctx).Where("org_id = ? AND code = ?", scope.OrganizationID(), options.Code).Exist(new(biz.ProductInitialization))
			if err != nil {
				return nil, err
			}
		}
		if duplicate {
			return nil, ErrDuplicate
		}
		op = &biz.ProductInitialization{OrgID: scope.OrganizationID(), ActorID: scope.Actor().ID, RequestID: options.RequestID, Code: options.Code, Name: options.Name, Category: options.Category, OwnerID: options.OwnerID, Stage: "REPOSITORY"}
		if err := db.Insert(ctx, op); err != nil {
			return nil, err
		}
		if err := biz.RecordOperation(ctx, &biz.OperationAudit{OrgID: op.OrgID, ActorID: scope.Actor().ID, Action: "product.initialize", ResourceType: "product_initialization", ResourceID: op.RequestID, Outcome: "success", RequestID: op.RequestID}); err != nil {
			return nil, err
		}
		return op, nil
	})
}

func RetryInitialization(ctx context.Context, scope *access.Context, requestID string) (*biz.ProductInitialization, error) {
	if err := scope.RequireMasterData(ctx, true); err != nil {
		return nil, err
	}
	release, err := globallock.Lock(ctx, fmt.Sprintf("biz_product_init:%d", scope.OrganizationID()))
	if err != nil {
		return nil, err
	}
	defer release()
	op, exists, err := db.Get[biz.ProductInitialization](ctx, builder.Eq{"org_id": scope.OrganizationID(), "request_id": requestID})
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, ErrNotFound
	}
	return resumeInitialization(ctx, scope, op)
}

func PendingInitializations(ctx context.Context, scope *access.Context) ([]*biz.ProductInitialization, error) {
	if err := scope.RequireMasterData(ctx, true); err != nil {
		return nil, err
	}
	var ops []*biz.ProductInitialization
	err := db.GetEngine(ctx).Where("org_id = ? AND stage <> ?", scope.OrganizationID(), "READY").Asc("id").Find(&ops)
	return ops, err
}

func resumeInitialization(ctx context.Context, scope *access.Context, op *biz.ProductInitialization) (_ *biz.ProductInitialization, errRet error) {
	if op.Stage == "READY" {
		_, _, err := Get(ctx, scope, op.ProductID)
		return op, err
	}
	defer func() {
		if errRet != nil {
			op.Failed = true
			op.FailureCode = "initialization_step_failed"
			if errors.Is(errRet, ErrInitializationChanged) {
				op.FailureCode = "initialization_changed"
			}
			log.Error("Product initialization failed [org=%d request=%s stage=%s]: %v", op.OrgID, op.RequestID, op.Stage, errRet)
			_, _ = db.GetEngine(ctx).Where("id = ? AND org_id = ?", op.ID, op.OrgID).Cols("failed", "failure_code").Update(op)
		}
	}()
	repo, err := initializeRepository(ctx, scope, op)
	if err != nil {
		return op, err
	}
	if _, err := scope.RequireRepository(ctx, repo.ID, unit.TypeCode, perm.AccessModeWrite); err != nil {
		return op, err
	}
	if op.Stage == "REPOSITORY" {
		op.Stage = "FILES"
		if err := saveInitialization(ctx, op); err != nil {
			return op, err
		}
	}
	if op.Stage == "FILES" {
		op.InitSHA, err = initializeFiles(ctx, scope, repo, op)
		if err != nil {
			return op, err
		}
		op.Stage = "PROTECTION"
		if err := saveInitialization(ctx, op); err != nil {
			return op, err
		}
	}
	if op.Stage == "PROTECTION" {
		if err := initializeProtection(ctx, repo, op); err != nil {
			return op, err
		}
		op.Stage = "REGISTER"
		if err := saveInitialization(ctx, op); err != nil {
			return op, err
		}
	}
	if op.Stage == "REGISTER" {
		if err := initializeProtection(ctx, repo, op); err != nil {
			return op, err
		}
		p, exists, err := db.Get[biz.Product](ctx, builder.Eq{"org_id": op.OrgID, "repo_id": op.RepoID})
		if err != nil {
			return op, err
		}
		if exists && (p.Code != op.Code || p.Name != op.Name || p.Category != op.Category || p.OwnerID != op.OwnerID) {
			return op, ErrInitializationChanged
		}
		if !exists {
			p, err = Register(ctx, scope, repo.ID, op.Code, Fields{Name: op.Name, Category: op.Category, OwnerID: op.OwnerID}, op.RequestID)
			if err != nil {
				return op, err
			}
		}
		op.ProductID, op.Stage = p.ID, "READY"
		if err := saveInitialization(ctx, op); err != nil {
			return op, err
		}
	}
	return op, nil
}

func saveInitialization(ctx context.Context, op *biz.ProductInitialization) error {
	op.Failed, op.FailureCode = false, ""
	_, err := db.GetEngine(ctx).Where("id = ? AND org_id = ?", op.ID, op.OrgID).
		Cols("repo_id", "product_id", "init_sha", "stage", "failed", "failure_code").Update(op)
	return err
}

func initializationRepoName(op *biz.ProductInitialization) string {
	return "product-" + strings.ReplaceAll(op.RequestID, "-", "")
}

func initializeRepository(ctx context.Context, scope *access.Context, op *biz.ProductInitialization) (*repo_model.Repository, error) {
	if op.RepoID != 0 {
		repo, err := scope.RequireRepository(ctx, op.RepoID, unit.TypeCode, perm.AccessModeWrite)
		if err != nil {
			return nil, err
		}
		if repo.DefaultBranch != "main" || repo.IsMirror || repo.IsFork || repo.IsTemplate {
			return nil, ErrInitializationChanged
		}
		if err := recoverEmptyRepository(ctx, repo); err != nil {
			return nil, err
		}
		return repo, nil
	}
	name := initializationRepoName(op)
	repo, err := repo_model.GetRepositoryByName(ctx, op.OrgID, name)
	if repo_model.IsErrRepoNotExist(err) {
		org, err := user_model.GetUserByID(ctx, op.OrgID)
		if err != nil {
			return nil, err
		}
		allowed, err := organization.CanCreateOrgRepo(ctx, op.OrgID, scope.Actor().ID)
		if err != nil {
			return nil, err
		}
		if !allowed {
			return nil, access.ErrDenied
		}
		repo, err = repo_service.CreateRepositoryDirectly(ctx, scope.Actor(), org, repo_service.CreateRepoOptions{Name: name, IsPrivate: true, DefaultBranch: "main"}, true)
		if err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if repo.CreatedUnix < op.CreatedUnix || repo.IsMirror || repo.IsFork || repo.IsTemplate || repo.DefaultBranch != "main" {
		return nil, ErrInitializationChanged
	}
	op.RepoID = repo.ID
	if err := saveInitialization(ctx, op); err != nil {
		return nil, err
	}
	if err := recoverEmptyRepository(ctx, repo); err != nil {
		return nil, err
	}
	return repo, nil
}

func recoverEmptyRepository(ctx context.Context, repo *repo_model.Repository) error {
	exists, err := git.IsRepositoryExist(ctx, repo)
	if err != nil || exists {
		return err
	}
	if !repo.IsEmpty {
		return ErrInitializationChanged
	}
	if err := git.InitRepository(ctx, repo, repo.ObjectFormatName, repo.DefaultBranch); err != nil {
		return err
	}
	return git.CreateDelegateHooks(ctx, repo)
}

func initializationFiles(op *biz.ProductInitialization) (map[string]string, error) {
	metadata := struct {
		SchemaVersion int `yaml:"schemaVersion"`
		Product       struct {
			Code string `yaml:"code"`
			Name string `yaml:"name"`
		} `yaml:"product"`
		BOMSchemaVersion int `yaml:"bomSchemaVersion"`
	}{SchemaVersion: 1, BOMSchemaVersion: 1}
	metadata.Product.Code, metadata.Product.Name = op.Code, op.Name
	data, err := yaml.Marshal(metadata)
	if err != nil {
		return nil, err
	}
	return map[string]string{"product.yaml": string(data), "bom.csv": BOMHeader, "README.md": "# " + op.Name + "\n\n" + op.Code + "\n", "docs/.gitkeep": "", ".cola/initialization": op.RequestID + "\n"}, nil
}

func initializeFiles(ctx context.Context, scope *access.Context, repo *repo_model.Repository, op *biz.ProductInitialization) (string, error) {
	contents, err := initializationFiles(op)
	if err != nil {
		return "", err
	}
	gitRepo, closer, err := git.RepositoryFromContextOrOpen(ctx, repo)
	if err != nil {
		return "", err
	}
	defer closer.Close()
	commit, err := gitRepo.GetBranchCommit(ctx, repo.DefaultBranch)
	if err == nil {
		if commit.ParentCount() != 0 {
			return "", ErrInitializationChanged
		}
		entries, err := commit.Tree().ListEntriesRecursiveFast(ctx, gitRepo)
		if err != nil {
			return "", err
		}
		fileCount := 0
		for _, entry := range entries {
			if !entry.IsDir() {
				if !entry.IsRegular() {
					return "", ErrInitializationChanged
				}
				fileCount++
			}
		}
		if fileCount != len(contents) {
			return "", ErrInitializationChanged
		}
		for name, expected := range contents {
			content, err := commit.GetFileContent(ctx, gitRepo, name, 16*1024)
			if err != nil || content != expected {
				return "", ErrInitializationChanged
			}
		}
		return commit.ID.String(), nil
	}
	if !errors.Is(err, util.ErrNotExist) {
		return "", err
	}
	if !repo.IsEmpty {
		return "", ErrInitializationChanged
	}
	names := make([]string, 0, len(contents))
	for name := range contents {
		names = append(names, name)
	}
	slices.Sort(names)
	files := make([]*files_service.ChangeRepoFile, 0, len(names))
	for _, name := range names {
		files = append(files, &files_service.ChangeRepoFile{Operation: "create", TreePath: name, ContentReader: strings.NewReader(contents[name])})
	}
	result, err := files_service.ChangeRepoFiles(ctx, repo, scope.Actor(), &files_service.ChangeRepoFilesOptions{OldBranch: "main", NewBranch: "main", Message: "初始化产品及组成清单", Files: files})
	if err != nil {
		return "", err
	}
	return result.Commit.SHA, nil
}

func initializeProtection(ctx context.Context, repo *repo_model.Repository, op *biz.ProductInitialization) error {
	gitRepo, closer, err := git.RepositoryFromContextOrOpen(ctx, repo)
	if err != nil {
		return err
	}
	defer closer.Close()
	head, err := gitRepo.GetBranchCommitID(ctx, repo.DefaultBranch)
	if err != nil {
		return err
	}
	if head != op.InitSHA {
		return ErrInitializationChanged
	}
	rule, err := git_model.GetProtectedBranchRuleByName(ctx, repo.ID, repo.DefaultBranch)
	if err != nil {
		return err
	}
	if rule != nil {
		if rule.CanPush || rule.CanForcePush || rule.CanDelete || rule.EnableBypassAllowlist || rule.RequiredApprovals < 1 || !rule.BlockAdminMergeOverride || !rule.EnableApprovalsWhitelist || !rule.DismissStaleApprovals || !rule.BlockOnRejectedReviews || len(rule.ApprovalsWhitelistUserIDs)+len(rule.ApprovalsWhitelistTeamIDs) == 0 {
			return ErrInitializationChanged
		}
		return nil
	}
	rule = &git_model.ProtectedBranch{RepoID: repo.ID, RuleName: repo.DefaultBranch, ProtectedBranchConfig: git_model.ProtectedBranchConfig{RequiredApprovals: 1, EnableApprovalsWhitelist: true, BlockAdminMergeOverride: true, DismissStaleApprovals: true, BlockOnRejectedReviews: true}}
	if err := git_model.UpdateProtectBranch(ctx, repo, rule, git_model.WhitelistOptions{ApprovalsUserIDs: []int64{op.ActorID}}); err != nil {
		return err
	}
	if !slices.Contains(rule.ApprovalsWhitelistUserIDs, op.ActorID) {
		return ErrInitializationChanged
	}
	return nil
}
