// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

// dingTalkNoticeV438 is the send record of a task work notification (T17).
type dingTalkNoticeV438 struct {
	ID              int64     `xorm:"pk autoincr"`
	EventType       string    `xorm:"VARCHAR(40) NOT NULL INDEX"`
	TaskID          int64     `xorm:"INDEX NOT NULL DEFAULT 0"`
	RecipientUserID int64     `xorm:"INDEX NOT NULL DEFAULT 0"`
	DingTalkUserID  string    `xorm:"VARCHAR(128) NOT NULL DEFAULT ''"`
	TaskTitle       string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Content         string    `xorm:"TEXT"`
	Status          string    `xorm:"VARCHAR(20) NOT NULL INDEX"`
	FailureReason   string    `xorm:"TEXT"`
	AttemptCount    int       `xorm:"NOT NULL DEFAULT 0"`
	NextRetryAt     time.Time `xorm:"INDEX"`
	LastAttemptAt   *time.Time
	SentAt          *time.Time
	CreatedAt       time.Time `xorm:"created"`
	UpdatedAt       time.Time `xorm:"updated"`
}

func (dingTalkNoticeV438) TableName() string { return "odm_dingtalk_notice" }

// AddODMDingTalkNotice creates odm_dingtalk_notice (T17). New table only;
// existing tasks are not backfilled.
func AddODMDingTalkNotice(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(dingTalkNoticeV438)); err != nil {
		return fmt.Errorf("创建钉钉任务通知记录表失败: %w", err)
	}
	return nil
}
