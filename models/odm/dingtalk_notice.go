// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

// DingTalk task-notice event types (T17).
const (
	DingTalkNoticeEventReleased    = "task_released"
	DingTalkNoticeEventReassigned  = "task_reassigned"
	DingTalkNoticeEventPlanChanged = "task_plan_changed"
)

// DingTalk notice send statuses.
const (
	DingTalkNoticePending = "pending"
	DingTalkNoticeSent    = "sent"
	DingTalkNoticeFailed  = "failed"
	DingTalkNoticeSkipped = "skipped"
)

// DingTalkNotice is one work-notification send record. A failed row may be
// retried automatically or by an administrator; a skipped row means the
// recipient could not be notified (unbound or unavailable) and is not
// retried automatically.
type DingTalkNotice struct {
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

func (DingTalkNotice) TableName() string { return "odm_dingtalk_notice" }

func init() {
	db.RegisterModel(new(DingTalkNotice))
}

// EventTypeLabel is the Chinese name of the triggering event.
func (n *DingTalkNotice) EventTypeLabel() string {
	if n == nil {
		return ""
	}
	switch n.EventType {
	case DingTalkNoticeEventReleased:
		return "正式下达"
	case DingTalkNoticeEventReassigned:
		return "改派"
	case DingTalkNoticeEventPlanChanged:
		return "关键计划变更"
	default:
		return n.EventType
	}
}

// StatusLabel is the Chinese name of the send status.
func (n *DingTalkNotice) StatusLabel() string {
	if n == nil {
		return ""
	}
	switch n.Status {
	case DingTalkNoticePending:
		return "待发送"
	case DingTalkNoticeSent:
		return "已发送"
	case DingTalkNoticeFailed:
		return "失败"
	case DingTalkNoticeSkipped:
		return "已跳过"
	default:
		return n.Status
	}
}

// CanRetry reports whether an administrator may retry this record.
func (n *DingTalkNotice) CanRetry() bool {
	return n != nil && (n.Status == DingTalkNoticeFailed || n.Status == DingTalkNoticeSkipped)
}

func GetDingTalkNoticeByID(ctx context.Context, id int64) (*DingTalkNotice, error) {
	if id <= 0 {
		return nil, fmt.Errorf("通知记录无效")
	}
	item := new(DingTalkNotice)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取钉钉任务通知失败：%w", err)
	}
	if !has {
		return nil, fmt.Errorf("通知记录不存在")
	}
	return item, nil
}

// ListDingTalkNoticeReviews returns failed and skipped notices, newest first.
func ListDingTalkNoticeReviews(ctx context.Context, page, pageSize int) ([]*DingTalkNotice, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	engine := db.GetEngine(ctx).Where("status IN (?, ?)", DingTalkNoticeFailed, DingTalkNoticeSkipped)
	total, err := engine.Count(new(DingTalkNotice))
	if err != nil {
		return nil, 0, fmt.Errorf("统计钉钉任务通知失败：%w", err)
	}
	items := make([]*DingTalkNotice, 0)
	err = db.GetEngine(ctx).
		Where("status IN (?, ?)", DingTalkNoticeFailed, DingTalkNoticeSkipped).
		Desc("id").
		Limit(pageSize, (page-1)*pageSize).
		Find(&items)
	if err != nil {
		return nil, 0, fmt.Errorf("查询钉钉任务通知失败：%w", err)
	}
	return items, total, nil
}
