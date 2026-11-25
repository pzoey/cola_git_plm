// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package cron

import (
	"context"

	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/services/odm"
)

// Business change history is append-only and only kept for 30 days; the daily
// job deletes expired rows through the expire_at index in one statement.
func registerBusinessChangeHistoryCleanup() {
	RegisterTaskFatal("odm_business_change_history_cleanup", &BaseConfig{Enabled: true, RunAtStart: false, Schedule: "@every 24h"},
		func(ctx context.Context, _ *user_model.User, _ *BaseConfig) error {
			deleted, err := odm.CleanupBusinessChangeHistory(ctx)
			if err != nil {
				return err
			}
			if deleted > 0 {
				log.Info("Removed %d expired business change records", deleted)
			}
			return nil
		})
}

// A failed post-approval initialisation leaves the approval approved but the
// business side effect undone; the retry keeps the two states converging.
func registerApprovalExecutionRetry() {
	RegisterTaskFatal("odm_approval_execution_retry", &BaseConfig{Enabled: true, RunAtStart: false, Schedule: "@every 10m"},
		func(ctx context.Context, _ *user_model.User, _ *BaseConfig) error {
			retried, err := odm.RetryFailedApprovalExecutions(ctx, 50)
			if err != nil {
				return err
			}
			if retried > 0 {
				log.Info("Retried %d failed approval executions", retried)
			}
			return nil
		})
}
