// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

// One Chinese wording per status. Detail pages, list cells and the list filter
// options all take their labels from these functions, so a status never shows
// its English id and never reads differently on another page.

// EnabledStatusLabel is the 启用/停用 text of an enabled/disabled status.
func EnabledStatusLabel(status string) string {
	switch status {
	case "enabled":
		return "启用"
	case "disabled":
		return "停用"
	}
	return status
}

// RequirementStatusLabel is the label of a work item (requirement) status.
func RequirementStatusLabel(status string) string {
	switch status {
	case RequirementStatusOpen:
		return "待跟进"
	case RequirementStatusActive:
		return "处理中"
	case RequirementStatusClosed:
		return "已关闭"
	}
	if status == "" {
		return "—"
	}
	return status
}

// StatusLabel is the label of the work item status for templates.
func (r *ProjectRequirement) StatusLabel() string { return RequirementStatusLabel(r.Status) }

// ProjectTaskStatusLabel is the label of a work task status.
func ProjectTaskStatusLabel(status string) string {
	switch status {
	case ProjectTaskStatusPlanned:
		return "计划中"
	case ProjectTaskStatusPending:
		return "待处理"
	case ProjectTaskStatusInProgress:
		return "处理中"
	case ProjectTaskStatusCompleted:
		return "已完成"
	case ProjectTaskStatusRejected:
		return "已驳回"
	case ProjectTaskStatusCancelled:
		return "已取消"
	}
	return status
}

// StatusLabel is the label of the task status for templates.
func (t *ProjectTask) StatusLabel() string { return ProjectTaskStatusLabel(t.TaskStatus) }

// ProductStatusLabel is the label of a product status (planning, development,
// published, discontinued) or of a product version (scheme) status.
func ProductStatusLabel(status string) string {
	switch status {
	case ProductStatusPlanning:
		return "规划中"
	case ProductVersionStatusDraft:
		return "草稿"
	case ProductVersionStatusDiscussing:
		return "沟通中"
	case ProductVersionStatusConfirmed:
		return "已确认"
	case "development":
		return "开发中"
	case "published", "released":
		return "已发布"
	case "discontinued":
		return "已停用"
	case "archived":
		return "已归档"
	}
	return status
}

// StatusLabel is the label of the product status for templates.
func (p *Product) StatusLabel() string { return ProductStatusLabel(p.ProductStatus) }

// ProjectStatusLabel is the label of an opportunity (project) execution status.
func ProjectStatusLabel(status string) string {
	switch status {
	case ProjectStatusPendingFollowup:
		return "待跟进"
	case ProjectStatusNotStarted:
		return "未开始"
	case ProjectStatusInProgress:
		return "进行中"
	case ProjectStatusCompleted:
		return "已完成"
	case ProjectStatusCancelled:
		return "已取消"
	}
	return status
}

// StatusLabel is the label of the execution status for templates.
func (p *Project) StatusLabel() string { return ProjectStatusLabel(p.ProjectStatus) }
