// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package composition

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	schema "gitea.dev/modules/biz/composition"
	"gitea.dev/modules/git"
	"gitea.dev/modules/util"
	"gitea.dev/services/biz/access"
	"gitea.dev/services/biz/product"

	"xorm.io/builder"
)

type Snapshot struct {
	SHA        string
	BOMBlobSHA string
	Metadata   schema.Metadata
	Rows       []schema.Row
	CSV        string
}

type Preview struct {
	Rows     []schema.Row
	CSV      string
	Changes  []schema.Change
	Summary  string
	Warnings []string
}

func Read(ctx context.Context, scope *access.Context, productID int64, ref string) (*Snapshot, error) {
	_, repo, err := product.Get(ctx, scope, productID)
	if err != nil {
		return nil, err
	}
	if ref == "" {
		ref = "refs/heads/" + repo.DefaultBranch
	}
	if len(ref) > 512 || strings.ContainsFunc(ref, unicode.IsControl) {
		return nil, schema.ErrInvalid
	}
	if _, err := git.NewIDFromString(ref); err != nil {
		if !strings.HasPrefix(ref, git.BranchPrefix) && !strings.HasPrefix(ref, git.TagPrefix) {
			ref = git.BranchPrefix + ref
		}
		if !git.IsValidRefPattern(ref) || strings.ContainsAny(ref, "*?") {
			return nil, schema.ErrInvalid
		}
	}
	gitRepo, closer, err := git.RepositoryFromContextOrOpen(ctx, repo)
	if err != nil {
		return nil, err
	}
	defer closer.Close()
	commit, err := gitRepo.GetCommit(ctx, ref)
	if err != nil {
		return nil, err
	}
	metadataEntry, err := commit.GetTreeEntryByPath(ctx, gitRepo, "product.yaml")
	if err != nil {
		return nil, err
	}
	if !metadataEntry.IsRegular() {
		return nil, schema.ErrInvalid
	}
	metadata, err := commit.GetFileContent(ctx, gitRepo, "product.yaml", 16*1024+1)
	if err != nil {
		return nil, err
	}
	m, err := schema.ParseMetadata([]byte(metadata))
	if err != nil {
		return nil, err
	}
	entry, err := commit.GetTreeEntryByPath(ctx, gitRepo, "bom.csv")
	if err != nil {
		return nil, err
	}
	if !entry.IsRegular() {
		return nil, schema.ErrInvalid
	}
	content, err := commit.GetFileContent(ctx, gitRepo, "bom.csv", schema.MaxBytes+1)
	if err != nil {
		return nil, err
	}
	rows, err := schema.Parse([]byte(content))
	if err != nil {
		return nil, err
	}
	return &Snapshot{SHA: commit.ID.String(), BOMBlobSHA: entry.ID.String(), Metadata: m, Rows: rows, CSV: content}, nil
}

func FromCSV(ctx context.Context, scope *access.Context, baseline []schema.Row, content string) (*Preview, error) {
	rows, err := schema.Parse([]byte(content))
	if err != nil {
		return nil, err
	}
	return FromRows(ctx, scope, baseline, rows)
}

func FromRows(ctx context.Context, scope *access.Context, baseline, rows []schema.Row) (*Preview, error) {
	if err := scope.RequireMasterData(ctx, false); err != nil {
		return nil, err
	}
	rows, err := schema.Normalize(rows)
	if err != nil {
		return nil, err
	}
	baseline, err = schema.Normalize(baseline)
	if err != nil {
		return nil, err
	}
	old := make(map[string]schema.Row, len(baseline))
	for _, r := range baseline {
		old[r.LineID] = r
	}
	warnings := make([]string, 0)
	for _, r := range rows {
		m, found, err := db.Get[biz.Material](ctx, builder.Eq{"org_id": scope.OrganizationID(), "code": r.MaterialCode})
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, fmt.Errorf("FromRows: %w: material %s is not in this enterprise", schema.ErrInvalid, r.MaterialCode)
		}
		if m.Disabled {
			if original, ok := old[r.LineID]; !ok || original != r {
				return nil, fmt.Errorf("FromRows: %w: inactive material %s cannot be added or changed", schema.ErrInvalid, r.MaterialCode)
			}
			warnings = append(warnings, r.MaterialCode)
		}
	}
	data, err := schema.Serialize(rows)
	if err != nil {
		return nil, err
	}
	changes, err := schema.Diff(baseline, rows)
	if err != nil {
		return nil, err
	}
	return &Preview{Rows: rows, CSV: string(data), Changes: changes, Summary: schema.Summary(changes), Warnings: warnings}, nil
}

func IsInvalid(err error) bool {
	return errors.Is(err, schema.ErrInvalid) || errors.Is(err, util.ErrNotExist)
}
