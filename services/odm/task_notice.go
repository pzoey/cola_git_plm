// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"

	activities_model "gitea.dev/models/activities"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	notify_service "gitea.dev/services/notify"
)

// Reasons shown in the "assignee changed" task notice.
const (
	TaskAssignReasonManual      = "手动调整"
	TaskAssignReasonBatch       = "批量指派"
	TaskAssignReasonOffboarded  = "离职交接"
	TaskAssignReasonTransferred = "调动交接"
)

// Task notices (decisions 4/5): only the new assignee is told, in the Gitea
// notification list (source NotificationSourceODMTask, repo_id=0, no issue)
// and through DingTalk. Everything here runs after the business write commits;
// failures are logged and never returned.

func odmTaskNoticeTitle(task *odm_model.ProjectTask) string {
	title := strings.TrimSpace(task.TaskTitle)
	if title == "" {
		title = fmt.Sprintf("#%d", task.ID)
	}
	return title
}

func createODMTaskInAppNotice(ctx context.Context, task *odm_model.ProjectTask, updatedBy int64, content string) {
	if task == nil || task.ID <= 0 || task.AssigneeID <= 0 {
		return
	}
	if _, err := activities_model.CreateODMTaskNotification(ctx, task.AssigneeID, task.ID, updatedBy, content); err != nil {
		log.Warn("ODM task in-app notice failed: task=%d user=%d: %v", task.ID, task.AssigneeID, err)
		return
	}
	notify_service.NotificationCountChange(ctx, task.AssigneeID)
}

func odmTaskNoticeActorID(doer *user_model.User) int64 {
	if doer == nil {
		return 0
	}
	return doer.ID
}

// notifyReleasedProjectTask sends "收到任务" when a task is formally released.
func notifyReleasedProjectTask(ctx context.Context, doer *user_model.User, task *odm_model.ProjectTask) {
	if task == nil || task.AssigneeID <= 0 {
		return
	}
	message := fmt.Sprintf("你收到一个新任务《%s》", odmTaskNoticeTitle(task))
	createODMTaskInAppNotice(ctx, task, odmTaskNoticeActorID(doer), message)
	notifyProjectTaskDingTalkMessage(ctx, odm_model.DingTalkNoticeEventReleased, task, message)
}

// notifyReassignedProjectTask sends "人员变更" to the new assignee of a released
// task. Planned tasks are not notified (they are told on release).
func notifyReassignedProjectTask(ctx context.Context, doer *user_model.User, task *odm_model.ProjectTask, previousAssigneeID int64, previousStatus, reason string) {
	if task == nil || !projectTaskAlreadyReleased(previousStatus) {
		return
	}
	if task.AssigneeID <= 0 || task.AssigneeID == previousAssigneeID {
		return
	}
	from := "（无）"
	if previousAssigneeID > 0 {
		if u, err := user_model.GetUserByID(ctx, previousAssigneeID); err == nil {
			from = u.DisplayName()
		} else {
			from = fmt.Sprintf("#%d", previousAssigneeID)
		}
	}
	message := fmt.Sprintf("任务《%s》的处理人由 %s 变更为你", odmTaskNoticeTitle(task), from)
	if reason = strings.TrimSpace(reason); reason != "" {
		message += "（原因：" + reason + "）"
	}
	createODMTaskInAppNotice(ctx, task, odmTaskNoticeActorID(doer), message)
	notifyProjectTaskDingTalkMessage(ctx, odm_model.DingTalkNoticeEventReassigned, task, message)
}

// MarkODMTaskNoticesRead marks the viewer's notices of one task as read.
func MarkODMTaskNoticesRead(ctx context.Context, userID, taskID int64) {
	if userID <= 0 || taskID <= 0 {
		return
	}
	changed, err := activities_model.SetODMTaskNotificationsRead(ctx, userID, taskID)
	if err != nil {
		log.Warn("mark ODM task notices read failed: task=%d user=%d: %v", taskID, userID, err)
		return
	}
	if changed > 0 {
		notify_service.NotificationCountChange(ctx, userID)
	}
}
