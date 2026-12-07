// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	system_model "gitea.dev/models/system"
)

const (
	AutomationMailWorkItems = "mail_work_items"
	AutomationProjectReview = "project_review"

	mailWorkItemsSinceKey = "odm.automation.mail_work_items.since"
	projectReviewEnabledKey = "odm.automation.project_review.enabled"
)

type AutomationTasks struct {
	MailWorkItemsSince time.Time
	ProjectReview      bool
	AIEnabled          bool
}

func GetAutomationTasks(ctx context.Context) (AutomationTasks, error) {
	var tasks AutomationTasks
	_, settings, err := system_model.GetAllSettings(ctx)
	if err != nil {
		return tasks, err
	}
	if raw := settings[mailWorkItemsSinceKey]; raw != "" {
		tasks.MailWorkItemsSince, err = time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			return tasks, errors.New("邮件自动化的启用时间无效")
		}
	}
	tasks.AIEnabled = settings[aiEnabledKey] == "true"
	if value, exists := settings[projectReviewEnabledKey]; exists {
		tasks.ProjectReview = value == "true"
	} else if raw := settings[aiAssistantKey]; raw != "" {
		// Retain the existing site setting until an administrator saves this
		// specific task on the new page.
		var previous AIAssistantSettings
		if err := json.Unmarshal([]byte(raw), &previous); err != nil {
			return tasks, err
		}
		tasks.ProjectReview = previous.ProjectReviewAutomation
	}
	return tasks, nil
}

func SaveAutomationTask(ctx context.Context, task string, enabled bool) error {
	switch task {
	case AutomationMailWorkItems:
		value := ""
		if enabled {
			current, err := GetAutomationTasks(ctx)
			if err != nil {
				return err
			}
			if !current.MailWorkItemsSince.IsZero() {
				return nil
			}
			value = time.Now().UTC().Format(time.RFC3339Nano)
		}
		return system_model.SetSettings(ctx, map[string]string{mailWorkItemsSinceKey: value})
	case AutomationProjectReview:
		value := "false"
		if enabled {
			value = "true"
		}
		return system_model.SetSettings(ctx, map[string]string{projectReviewEnabledKey: value})
	default:
		return errors.New("未知的自动化任务")
	}
}
