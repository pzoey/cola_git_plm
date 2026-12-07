// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package cron

import (
	"context"
	user_model "gitea.dev/models/user"
	mail_service "gitea.dev/services/mail"
	odm_service "gitea.dev/services/odm"
)

func registerPersonalMail() {
	RegisterTaskFatal("personal_mail_receive", &BaseConfig{Enabled: true, RunAtStart: true, Schedule: "@every 30s"}, func(ctx context.Context, _ *user_model.User, _ *BaseConfig) error {
		return mail_service.RunSchedule(ctx)
	})
	RegisterTaskFatal("personal_mail_work_item_automation", &BaseConfig{Enabled: true, RunAtStart: false, Schedule: "@every 1m"}, func(ctx context.Context, _ *user_model.User, _ *BaseConfig) error {
		return odm_service.RunMailRequirementAutomation(ctx)
	})
}
