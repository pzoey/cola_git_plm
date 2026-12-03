// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
)

// dingTalkNoticeMaxAttempts is the first send plus four automatic retries.
const dingTalkNoticeMaxAttempts = 5

var dingTalkNoticeBackoff = []time.Duration{
	time.Minute,
	5 * time.Minute,
	15 * time.Minute,
	30 * time.Minute,
}

// DingTalkTaskNoticeInput is one task work notification to enqueue.
type DingTalkTaskNoticeInput struct {
	EventType       string
	TaskID          int64
	TaskTitle       string
	RecipientUserID int64
	// Message, when set, replaces the default sentence (link still appended).
	Message string
}

// EnqueueDingTalkTaskNotice writes a send record and attempts delivery.
// A delivery failure is stored on the record and never returned as a
// business error: the caller must invoke this after the business transaction
// has committed.
func EnqueueDingTalkTaskNotice(ctx context.Context, input DingTalkTaskNoticeInput) error {
	if enabled, err := setting.DingTalkTaskNotificationsEnabled(); err != nil {
		return fmt.Errorf("读取 ColaFlow 钉钉通知配置失败：%w", err)
	} else if !enabled {
		return nil
	}
	eventType := strings.TrimSpace(input.EventType)
	if eventType != odm_model.DingTalkNoticeEventReleased &&
		eventType != odm_model.DingTalkNoticeEventReassigned &&
		eventType != odm_model.DingTalkNoticeEventPlanChanged {
		return fmt.Errorf("不支持的任务通知类型")
	}
	notice := &odm_model.DingTalkNotice{
		EventType:       eventType,
		TaskID:          input.TaskID,
		RecipientUserID: input.RecipientUserID,
		TaskTitle:       strings.TrimSpace(input.TaskTitle),
		Content:         dingTalkNoticeContent(eventType, strings.TrimSpace(input.TaskTitle), input.TaskID),
		Status:          odm_model.DingTalkNoticePending,
	}
	if message := strings.TrimSpace(input.Message); message != "" {
		notice.Content = "【ColaFlow】" + message + "。" + dingTalkTaskLink(input.TaskID)
	}
	if err := db.Insert(ctx, notice); err != nil {
		return fmt.Errorf("登记钉钉任务通知失败：%w", err)
	}
	deliverDingTalkNotice(ctx, notice)
	return nil
}

func dingTalkNoticeContent(eventType, title string, taskID int64) string {
	if title == "" {
		title = fmt.Sprintf("#%d", taskID)
	}
	verb := "有更新"
	switch eventType {
	case odm_model.DingTalkNoticeEventReleased:
		verb = "已正式下达"
	case odm_model.DingTalkNoticeEventReassigned:
		verb = "已改派给你"
	case odm_model.DingTalkNoticeEventPlanChanged:
		verb = "计划已调整"
	}
	content := fmt.Sprintf("【ColaFlow】任务%s：「%s」。", verb, title)
	if link := dingTalkTaskLink(taskID); link != "" {
		content += link
	}
	return content
}

func dingTalkTaskLink(taskID int64) string {
	if setting.AppURL == "" || taskID <= 0 {
		return ""
	}
	return strings.TrimSuffix(setting.AppURL, "/") + fmt.Sprintf("/odm/tasks/%d", taskID)
}

func deliverDingTalkNotice(ctx context.Context, notice *odm_model.DingTalkNotice) {
	if notice == nil || notice.ID <= 0 {
		return
	}
	now := time.Now()
	notice.AttemptCount++
	notice.LastAttemptAt = &now
	notice.UpdatedAt = now

	if reason, ok := dingTalkNoticeSkipReason(ctx, notice); ok {
		notice.Status = odm_model.DingTalkNoticeSkipped
		notice.FailureReason = reason
		notice.NextRetryAt = time.Time{}
		if err := saveDingTalkNotice(ctx, notice); err != nil {
			log.Warn("DingTalk notice %d skip could not be recorded: %v", notice.ID, err)
		}
		return
	}

	if err := sendDingTalkNotice(ctx, notice); err != nil {
		notice.Status = odm_model.DingTalkNoticeFailed
		notice.FailureReason = compactNoticeReason(err.Error())
		if notice.AttemptCount < dingTalkNoticeMaxAttempts {
			delay := dingTalkNoticeBackoff[min(notice.AttemptCount-1, len(dingTalkNoticeBackoff)-1)]
			notice.NextRetryAt = now.Add(delay)
		} else {
			notice.NextRetryAt = time.Time{}
		}
		if saveErr := saveDingTalkNotice(ctx, notice); saveErr != nil {
			log.Warn("DingTalk notice %d failure could not be recorded: %v", notice.ID, saveErr)
		}
		return
	}

	notice.Status = odm_model.DingTalkNoticeSent
	notice.FailureReason = ""
	notice.NextRetryAt = time.Time{}
	notice.SentAt = &now
	if err := saveDingTalkNotice(ctx, notice); err != nil {
		log.Warn("DingTalk notice %d success could not be recorded: %v", notice.ID, err)
	}
}

func dingTalkNoticeSkipReason(ctx context.Context, notice *odm_model.DingTalkNotice) (string, bool) {
	if notice.RecipientUserID <= 0 {
		return "未指定处理人", true
	}
	user, err := user_model.GetUserByID(ctx, notice.RecipientUserID)
	if err != nil || user == nil || !user.IsActive || user.ProhibitLogin || user.IsOrganization() {
		return "处理人账号不可用", true
	}
	externalID, employment, err := dingTalkBindingOf(ctx, notice.RecipientUserID)
	if err != nil {
		return "", false
	}
	if externalID == "" {
		return "未绑定钉钉账号", true
	}
	if employment != orgActive {
		return "钉钉账号已停用或离职", true
	}
	notice.DingTalkUserID = externalID
	return "", false
}

func dingTalkBindingOf(ctx context.Context, plmUserID int64) (string, string, error) {
	if plmUserID <= 0 {
		return "", "", nil
	}
	row := new(odm_model.OrganizationEmployee)
	has, err := db.GetEngine(ctx).
		Where("plm_user_id = ?", plmUserID).
		Get(row)
	if err != nil {
		return "", "", fmt.Errorf("查询钉钉账号映射失败：%w", err)
	}
	if !has {
		return "", "", nil
	}
	return strings.TrimSpace(row.ExternalUserID), strings.TrimSpace(row.EmploymentStatus), nil
}

func sendDingTalkNotice(ctx context.Context, notice *odm_model.DingTalkNotice) error {
	settings, err := dingTalkSettings(ctx)
	if err != nil {
		return err
	}
	if !settings.Enabled {
		return fmt.Errorf("钉钉集成未启用")
	}
	config, err := loadDingTalkConfig(ctx)
	if err != nil {
		return err
	}
	config.AgentID = strings.TrimSpace(settings.AgentID)
	if config.AgentID == "" {
		return fmt.Errorf("钉钉应用未配置 AgentId，无法发送工作通知")
	}
	if strings.TrimSpace(notice.DingTalkUserID) == "" {
		return fmt.Errorf("钉钉工作通知缺少接收人")
	}
	client := &dingTalkClient{settings: config}
	return client.sendWorkNotification(ctx, config.AgentID, []string{notice.DingTalkUserID}, notice.Content)
}

func saveDingTalkNotice(ctx context.Context, notice *odm_model.DingTalkNotice) error {
	_, err := db.GetEngine(ctx).ID(notice.ID).
		Cols("dingtalk_user_id", "status", "failure_reason", "attempt_count", "next_retry_at", "last_attempt_at", "sent_at", "updated_at").
		Update(notice)
	if err != nil {
		return fmt.Errorf("更新钉钉任务通知失败：%w", err)
	}
	return nil
}

func compactNoticeReason(detail string) string {
	detail = strings.TrimSpace(detail)
	if len([]rune(detail)) > 500 {
		return string([]rune(detail)[:500])
	}
	return detail
}

// DispatchDueDingTalkNotices sends pending notices and failed notices whose
// automatic retry time has come. It is used by the cron task.
func DispatchDueDingTalkNotices(ctx context.Context, limit int) (int, error) {
	if enabled, err := setting.DingTalkTaskNotificationsEnabled(); err != nil {
		return 0, fmt.Errorf("读取 ColaFlow 钉钉通知配置失败：%w", err)
	} else if !enabled {
		return 0, nil
	}
	if limit <= 0 {
		limit = 50
	}
	items := make([]*odm_model.DingTalkNotice, 0)
	err := db.GetEngine(ctx).
		Where("(status = ?) OR (status = ? AND attempt_count < ? AND next_retry_at <= ? AND next_retry_at > ?)",
			odm_model.DingTalkNoticePending,
			odm_model.DingTalkNoticeFailed,
			dingTalkNoticeMaxAttempts,
			time.Now(),
			time.Unix(0, 0)).
		Asc("id").
		Limit(limit).
		Find(&items)
	if err != nil {
		return 0, fmt.Errorf("查询待重试钉钉任务通知失败：%w", err)
	}
	for _, notice := range items {
		deliverDingTalkNotice(ctx, notice)
	}
	return len(items), nil
}

// ListDingTalkNoticeReviews is the admin page list of failed and skipped notices.
func ListDingTalkNoticeReviews(ctx context.Context, page, pageSize int) ([]*odm_model.DingTalkNotice, int64, error) {
	return odm_model.ListDingTalkNoticeReviews(ctx, page, pageSize)
}

// RetryDingTalkNotice is the manual retry from the DingTalk integration page.
// Failed and skipped records may be retried; a successful send is not sent again.
func RetryDingTalkNotice(ctx context.Context, doer *user_model.User, noticeID int64) (*odm_model.DingTalkNotice, error) {
	if enabled, err := setting.DingTalkTaskNotificationsEnabled(); err != nil {
		return nil, fmt.Errorf("读取 ColaFlow 钉钉通知配置失败：%w", err)
	} else if !enabled {
		return nil, fmt.Errorf("钉钉工作通知开关已关闭，请先开启后再重试")
	}
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("当前用户无效")
	}
	notice, err := odm_model.GetDingTalkNoticeByID(ctx, noticeID)
	if err != nil {
		return nil, err
	}
	if notice.Status == odm_model.DingTalkNoticeSent {
		return notice, fmt.Errorf("该通知已经发送成功，不能重复发送")
	}
	if notice.Status != odm_model.DingTalkNoticeFailed && notice.Status != odm_model.DingTalkNoticeSkipped {
		return notice, fmt.Errorf("当前状态不允许重试")
	}
	notice.Status = odm_model.DingTalkNoticePending
	notice.NextRetryAt = time.Time{}
	notice.UpdatedAt = time.Now()
	if err := saveDingTalkNotice(ctx, notice); err != nil {
		return nil, err
	}
	deliverDingTalkNotice(ctx, notice)
	return odm_model.GetDingTalkNoticeByID(ctx, notice.ID)
}

// notifyProjectTaskDingTalk is called after the business write has committed.
// Enqueue errors are logged and never returned to the operator.
func notifyProjectTaskDingTalk(ctx context.Context, eventType string, task *odm_model.ProjectTask) {
	notifyProjectTaskDingTalkMessage(ctx, eventType, task, "")
}

func notifyProjectTaskDingTalkMessage(ctx context.Context, eventType string, task *odm_model.ProjectTask, message string) {
	if task == nil || task.ID <= 0 {
		return
	}
	err := EnqueueDingTalkTaskNotice(ctx, DingTalkTaskNoticeInput{
		EventType:       eventType,
		TaskID:          task.ID,
		TaskTitle:       task.TaskTitle,
		RecipientUserID: task.AssigneeID,
		Message:         message,
	})
	if err != nil {
		log.Warn("DingTalk task notice enqueue failed: task=%d event=%s: %v", task.ID, eventType, err)
	}
}

func projectTaskAlreadyReleased(status string) bool {
	return status != "" && status != odm_model.ProjectTaskStatusPlanned
}

func odmDateTimeEqual(a, b time.Time) bool {
	if a.IsZero() && b.IsZero() {
		return true
	}
	if a.IsZero() || b.IsZero() {
		return false
	}
	return a.Unix() == b.Unix()
}

func notifyProjectTaskPlanChanged(ctx context.Context, task *odm_model.ProjectTask, previousStatus string, startedAtBefore, dueAtBefore time.Time) {
	if task == nil || !projectTaskAlreadyReleased(previousStatus) {
		return
	}
	if odmDateTimeEqual(startedAtBefore, task.StartedAt) && odmDateTimeEqual(dueAtBefore, task.DueAt) {
		return
	}
	notifyProjectTaskDingTalk(ctx, odm_model.DingTalkNoticeEventPlanChanged, task)
}
