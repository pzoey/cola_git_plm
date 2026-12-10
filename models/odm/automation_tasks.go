// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"

	system_model "gitea.dev/models/system"
)

const (
	AutomationProjectReview = "project_review"

	projectReviewEnabledKey = "odm.automation.project_review.enabled"
)

type AutomationTasks struct {
	ProjectReview bool
	AIEnabled     bool
}

func GetAutomationTasks(ctx context.Context) (AutomationTasks, error) {
	var tasks AutomationTasks
	_, settings, err := system_model.GetAllSettings(ctx)
	if err != nil {
		return tasks, err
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
