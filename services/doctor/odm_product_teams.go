// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package doctor

import (
	"context"

	"gitea.dev/modules/log"
	"gitea.dev/services/odm"
)

func checkODMProductTeams(ctx context.Context, logger log.Logger, autofix bool) error {
	return odm.SyncAllProductTeams(ctx, logger, autofix)
}

func init() {
	Register(&Check{
		Title:       "Synchronize ODM product teams to Gitea Teams and branch protection",
		Name:        "odm-sync-product-teams",
		IsDefault:   false,
		Run:         checkODMProductTeams,
		Priority:    10,
		InitStorage: true,
	})
}
