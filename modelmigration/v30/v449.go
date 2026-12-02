// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// notificationV449 only declares the columns added for ODM task notifications.
type notificationV449 struct {
	ID         int64  `xorm:"pk autoincr"`
	ODMTaskID  int64  `xorm:"'odm_task_id' NOT NULL DEFAULT 0"`
	ODMContent string `xorm:"'odm_content' TEXT"`
}

func (notificationV449) TableName() string { return "notification" }

// AddODMTaskNotificationColumns lets the Gitea notification table carry ODM work task notifications (repo_id=0, no issue).
func AddODMTaskNotificationColumns(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(notificationV449),
	); err != nil {
		return fmt.Errorf("为站内通知增加工作任务字段失败: %w", err)
	}
	return nil
}
