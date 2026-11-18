// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package cron

import (
	"context"
	user_model "gitea.dev/models/user"
	odm_service "gitea.dev/services/odm"
)

func registerODMPortalExchange() {
	RegisterTaskFatal("odm_portal_exchange", &BaseConfig{Enabled: true, RunAtStart: true, Schedule: "@every 30s"}, func(ctx context.Context, _ *user_model.User, _ *BaseConfig) error {
		return odm_service.RunPortalMessageExchange(ctx)
	})
}
