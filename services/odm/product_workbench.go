package odm

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// ProductWorkbenchTasks applies the same project visibility gate as task detail,
// before sorting and limiting, so hidden tasks cannot displace visible due work.
func ProductWorkbenchTasks(ctx context.Context, doer *user_model.User, versionID int64) ([]*odm_model.ProjectTask, error) {
	if err := EnsureUserCanReadProductVersion(ctx, doer, versionID); err != nil {
		return nil, err
	}
	tasks := make([]*odm_model.ProjectTask, 0)
	if err := db.GetEngine(ctx).Where("product_version_id = ?", versionID).In("task_status", "pending", "in_progress").Find(&tasks); err != nil {
		return nil, err
	}
	visible := tasks[:0]
	for _, task := range tasks {
		ok, err := CanReadProject(ctx, doer, task.ProjectID)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		task.AssigneeName = "未分配"
		if u, err := user_model.GetUserByID(ctx, task.AssigneeID); err == nil {
			task.AssigneeName = u.DisplayName()
		}
		visible = append(visible, task)
	}
	sort.SliceStable(visible, func(i, j int) bool {
		a, b := visible[i], visible[j]
		if a.DueAt.IsZero() != b.DueAt.IsZero() {
			return !a.DueAt.IsZero()
		}
		if !a.DueAt.Equal(b.DueAt) {
			return a.DueAt.Before(b.DueAt)
		}
		return a.ID > b.ID
	})
	if len(visible) > 5 {
		visible = visible[:5]
	}
	return visible, nil
}

type WorkspaceHistoryItem struct {
	Workspace                                         *odm_model.CommitWorkspace
	Code, Description, Author, StatusLabel, TaskTitle string
	VersionLabel                                      string
	TaskID                                            int64
	CreatedAt                                         time.Time
}

func WorkspaceStatusLabel(status string) string {
	switch status {
	case "open":
		return "暂存"
	case "pending_approval":
		return "审批中"
	case "approved", "approved_pending_commit":
		return "已批准"
	case "rejected":
		return "已拒绝"
	case "withdrawn", "discarded":
		return "已撤回"
	case "cancelled":
		return "已取消"
	case "committing":
		return "提交中"
	case "recovery_required":
		return "待恢复"
	case "completed":
		return "已完成"
	default:
		return status
	}
}

func ProductWorkspaceHistory(ctx context.Context, doer *user_model.User, versionID int64) ([]WorkspaceHistoryItem, error) {
	if err := EnsureUserCanReadProductVersion(ctx, doer, versionID); err != nil {
		return nil, err
	}
	rows := make([]*odm_model.CommitWorkspace, 0)
	// Include drafts without SHA: Git history alone cannot describe ongoing work.
	if err := db.GetEngine(ctx).Where("product_version_id = ?", versionID).Desc("created_at", "id").Find(&rows); err != nil {
		return nil, err
	}
	items := make([]WorkspaceHistoryItem, 0, len(rows))
	for _, w := range rows {
		item, err := decorateWorkspaceHistory(ctx, doer, w)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func decorateWorkspaceHistory(ctx context.Context, doer *user_model.User, w *odm_model.CommitWorkspace) (WorkspaceHistoryItem, error) {
	item := WorkspaceHistoryItem{Workspace: w, Code: fmt.Sprintf("EC-%06d", w.ID), Description: strings.TrimSpace(strings.Split(w.CommitMessage, "\n")[0]), CreatedAt: w.CreatedAt, StatusLabel: WorkspaceStatusLabel(w.Status), Author: fmt.Sprintf("用户 #%d", w.OwnerUserID)}
	if item.Description == "" {
		item.Description = "工程变更准备中"
	}
	if u, err := user_model.GetUserByID(ctx, w.OwnerUserID); err == nil {
		item.Author = u.DisplayName()
	}
	if w.TaskID > 0 {
		if task, err := GetProjectTaskByID(ctx, w.TaskID); err == nil {
			ok, err := CanReadProject(ctx, doer, task.ProjectID)
			if err != nil {
				return WorkspaceHistoryItem{}, err
			}
			if ok {
				item.TaskID = task.ID
				item.TaskTitle = w.TaskTitle
				if item.TaskTitle == "" {
					item.TaskTitle = task.TaskTitle
				}
			} else {
				item.TaskTitle = "关联任务（无访问权限）"
			}
		}
	}
	return item, nil
}

// TaskWorkspaceHistory includes in-progress workspaces, across all target versions.
// A project membership does not grant access to the associated engineering data.
func TaskWorkspaceHistory(ctx context.Context, doer *user_model.User, taskID int64) ([]WorkspaceHistoryItem, error) {
	task, err := GetProjectTaskByID(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if err := EnsureCanReadProject(ctx, doer, task.ProjectID); err != nil {
		return nil, err
	}
	rows := make([]*odm_model.CommitWorkspace, 0)
	if err := db.GetEngine(ctx).Where("task_id = ?", taskID).Desc("created_at", "id").Find(&rows); err != nil {
		return nil, err
	}
	items := make([]WorkspaceHistoryItem, 0, len(rows))
	for _, w := range rows {
		ok, err := CanReadProductVersionData(ctx, doer, w.ProductVersionID)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		version, err := odm_model.GetProductVersionByID(ctx, w.ProductVersionID)
		if err != nil {
			return nil, err
		}
		if version.ProductID != w.ProductID {
			continue
		}
		item, err := decorateWorkspaceHistory(ctx, doer, w)
		if err != nil {
			return nil, err
		}
		item.VersionLabel = version.VersionName
		if item.VersionLabel == "" {
			item.VersionLabel = version.VersionCode
		}
		items = append(items, item)
	}
	return items, nil
}
