// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package git

import (
	"path/filepath"
	"strings"
	"testing"

	"gitea.dev/modules/git/gitcmd"

	"github.com/stretchr/testify/require"
)

func TestCloneTagManagedIsolatesPublishedHistory(t *testing.T) {
	for _, annotated := range []bool{false, true} {
		name := "lightweight"
		if annotated {
			name = "annotated"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			sourcePath := filepath.Join(t.TempDir(), "source.git")
			require.NoError(t, CloneRepoToLocal(ctx, mockRepository("repo1_bare"), sourcePath, CloneRepoOptions{Bare: true}))
			source := mockRepository(sourcePath)
			baseline, _, err := gitcmd.NewCommand("rev-parse").AddDynamicArguments("refs/heads/master~1").WithRepo(source).RunStdString(ctx)
			require.NoError(t, err)
			baseline = strings.TrimSpace(baseline)
			later, _, err := gitcmd.NewCommand("rev-parse").AddDynamicArguments("refs/heads/master").WithRepo(source).RunStdString(ctx)
			require.NoError(t, err)
			later = strings.TrimSpace(later)
			require.NotEqual(t, baseline, later)
			tagCommand := gitcmd.NewCommand("tag")
			if annotated {
				tagCommand.AddArguments("--annotate", "--message=Released")
			}
			require.NoError(t, tagCommand.AddDashesAndList("published-baseline", baseline).
				WithEnv([]string{"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com"}).
				WithRepo(source).RunWithStderr(ctx))
			// A newer branch deliberately has the same name as the selected tag.
			require.NoError(t, gitcmd.NewCommand("update-ref").AddDynamicArguments("refs/heads/published-baseline", later).WithRepo(source).RunWithStderr(ctx))
			require.NoError(t, gitcmd.NewCommand("tag").AddDashesAndList("unpublished", later).WithRepo(source).RunWithStderr(ctx))

			targetPath := filepath.Join(t.TempDir(), "target.git")
			require.NoError(t, CloneTagManaged(ctx, source, mockRepository(targetPath), "published-baseline", "sha1"))
			target, err := OpenRepositoryLocal(ctx, targetPath)
			require.NoError(t, err)
			defer target.Close()
			tag, err := target.GetTag(ctx, "published-baseline")
			require.NoError(t, err)
			require.Equal(t, baseline, tag.Object.String())
			_, err = target.GetCommit(ctx, baseline)
			require.NoError(t, err)
			// No later commit object, development branch or unrelated tag is copied.
			_, err = target.GetCommit(ctx, later)
			require.Error(t, err)
			require.False(t, target.IsTagExist(ctx, "unpublished"))
			branches, _, err := target.GetBranchNames(ctx, 0, 0)
			require.NoError(t, err)
			require.Empty(t, branches)
		})
	}
}
