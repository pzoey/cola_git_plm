// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package doctor

import (
	"context"

	"gitea.dev/modules/log"
	"gitea.dev/services/odm"
)

func checkODMProductGitAccess(ctx context.Context, logger log.Logger, autofix bool) error {
	return odm.ReconcileAllProductGitAccess(ctx, logger, autofix)
}

func init() {
	Register(&Check{
		Title:       "Reconcile ODM project members with product Git permissions",
		Name:        "odm-sync-product-git-access",
		IsDefault:   false,
		Run:         checkODMProductGitAccess,
		Priority:    10,
		InitStorage: true,
	})
}
