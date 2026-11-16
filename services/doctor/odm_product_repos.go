// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package doctor

import (
	"context"

	"gitea.dev/modules/log"
	"gitea.dev/services/odm"
)

func checkODMProductRepoOwners(ctx context.Context, logger log.Logger, autofix bool) error {
	return odm.MigrateProductReposToSystemOrg(ctx, logger, autofix)
}

func init() {
	Register(&Check{
		Title:       "Migrate ODM product repositories to the system organization",
		Name:        "odm-migrate-product-repos",
		IsDefault:   false,
		Run:         checkODMProductRepoOwners,
		Priority:    9,
		InitStorage: true,
	})
}
