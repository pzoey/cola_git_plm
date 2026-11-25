// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package cron

import (
	"context"

	user_model "gitea.dev/models/user"
	"gitea.dev/services/odm"
)

func registerDingTalkOrganization() {
	RegisterTaskFatal("dingtalk_organization_sync", &BaseConfig{Enabled: true, RunAtStart: true, Schedule: "@every 24h"},
		func(ctx context.Context, _ *user_model.User, _ *BaseConfig) error {
			return odm.RunDingTalkSchedule(ctx)
		})
}
