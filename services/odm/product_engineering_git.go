// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"gitea.dev/modules/git"
	"gitea.dev/modules/git/gitcmd"
	"gitea.dev/modules/git/gitrepo"
)

// OpenProductEngineeringRepository refuses Git's implicit discovery of a parent
// repository when the expected product repository directory is not a Git repo.
func OpenProductEngineeringRepository(ctx context.Context, repo git.RepositoryFacade) (*git.Repository, io.Closer, error) {
	repoPath := gitrepo.RepoLocalPath(repo)
	expected, err := os.Stat(repoPath)
	if err != nil {
		return nil, nil, err
	}
	if !expected.IsDir() {
		return nil, nil, fmt.Errorf("product repository path is not a directory")
	}

	out, _, err := gitcmd.NewCommand("rev-parse", "--absolute-git-dir", "--is-bare-repository").WithRepo(repo).RunStdString(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("inspect product repository: %w", err)
	}
	actualPath, bare, ok := strings.Cut(strings.TrimSpace(out), "\n")
	if !ok || strings.TrimSpace(bare) != "true" {
		return nil, nil, fmt.Errorf("product repository is not a bare Git repository")
	}
	actual, err := os.Stat(actualPath)
	if err != nil {
		return nil, nil, err
	}
	if !os.SameFile(expected, actual) {
		return nil, nil, fmt.Errorf("Git resolved a repository outside the configured product repository")
	}
	return git.RepositoryFromContextOrOpen(ctx, repo)
}
