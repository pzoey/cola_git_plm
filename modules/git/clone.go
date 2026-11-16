// Copyright 2025 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package git

import (
	"context"
	"time"

	"gitea.dev/modules/git/gitcmd"
	"gitea.dev/modules/git/gitrepo"
)

// CloneExternalRepo clones an external repository to the managed repository.
func CloneExternalRepo(ctx context.Context, fromRemoteURL string, toRepo RepositoryFacade, opts CloneRepoOptions) error {
	return Clone(ctx, fromRemoteURL, gitrepo.RepoLocalPath(toRepo), opts)
}

// CloneRepoToLocal clones a managed repository to a local path.
func CloneRepoToLocal(ctx context.Context, fromRepo RepositoryFacade, toLocalPath string, opts CloneRepoOptions) error {
	return Clone(ctx, gitrepo.RepoLocalPath(fromRepo), toLocalPath, opts)
}

func CloneManaged(ctx context.Context, fromRepo, toRepo RepositoryFacade, opts CloneRepoOptions) error {
	return Clone(ctx, gitrepo.RepoLocalPath(fromRepo), gitrepo.RepoLocalPath(toRepo), opts)
}

// CloneTagManaged copies an exact tag and its full ancestry into a new bare repository.
// Explicit fetch avoids ambiguous branch/tag names and local clone hard links, which
// could otherwise expose objects from later, unpublished development commits.
func CloneTagManaged(ctx context.Context, fromRepo, toRepo RepositoryFacade, tagName, objectFormatName string) error {
	if err := InitRepositoryLocal(ctx, gitrepo.RepoLocalPath(toRepo), true, objectFormatName, ""); err != nil {
		return err
	}
	ref := TagPrefix + tagName
	return gitcmd.NewCommand("fetch", "--no-tags").
		AddDashesAndList(gitrepo.RepoLocalPath(fromRepo), ref+":"+ref).
		WithRepo(toRepo).
		WithTimeout(10 * time.Minute).
		RunWithStderr(ctx)
}
