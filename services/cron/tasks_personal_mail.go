// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package cron

import (
	"context"

	user_model "gitea.dev/models/user"
	mail_service "gitea.dev/services/mail"
)

func registerPersonalMail() {
	RegisterTaskFatal("personal_mail_receive", &BaseConfig{Enabled: true, RunAtStart: true, Schedule: "@every 30s"}, func(ctx context.Context, _ *user_model.User, _ *BaseConfig) error {
		return mail_service.RunSchedule(ctx)
	})
}
