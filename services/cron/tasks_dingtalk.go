// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package cron

import (
	"context"

	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/services/odm"
)

// The handler runs at startup and every 24h, but the service only downloads the
// directory when the last successful sync in odm_org_sync_log is older than 24h.
func registerDingTalkOrganization() {
	RegisterTaskFatal("dingtalk_organization_sync", &BaseConfig{Enabled: true, RunAtStart: true, Schedule: "@every 24h"},
		func(ctx context.Context, _ *user_model.User, _ *BaseConfig) error {
			return odm.RunDingTalkSchedule(ctx)
		})
}

// Failed task work notifications are retried on a backoff; skipped records wait
// for an administrator to retry after the binding or account is fixed.
func registerDingTalkNoticeRetry() {
	RegisterTaskFatal("dingtalk_notice_retry", &BaseConfig{Enabled: true, RunAtStart: false, Schedule: "@every 1m"},
		func(ctx context.Context, _ *user_model.User, _ *BaseConfig) error {
			processed, err := odm.DispatchDueDingTalkNotices(ctx, 50)
			if err != nil {
				return err
			}
			if processed > 0 {
				log.Info("Retried %d DingTalk task notices", processed)
			}
			return nil
		})
}
