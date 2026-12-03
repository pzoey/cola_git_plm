// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"path/filepath"
	"strconv"
	"sync"
)

const (
	colaflowConfigDir = "conf"
	colaflowConfigFile = "colaflow.ini"
	colaflowNoticeSection = "notifications"
	colaflowDingTalkTaskNoticeKey = "DINGTALK_TASK_NOTIFICATIONS_ENABLED"
)

var colaflowConfigMu sync.Mutex

// DingTalkTaskNotificationsEnabled reports whether task events may be sent to DingTalk.
// Missing configuration is deliberately treated as disabled for safe upgrades.
func DingTalkTaskNotificationsEnabled() (bool, error) {
	colaflowConfigMu.Lock()
	defer colaflowConfigMu.Unlock()

	cfg, err := NewConfigProviderFromFile(filepath.Join(CustomPath, colaflowConfigDir, colaflowConfigFile))
	if err != nil {
		return false, err
	}
	value, err := strconv.ParseBool(cfg.Section(colaflowNoticeSection).Key(colaflowDingTalkTaskNoticeKey).String())
	if err != nil {
		return false, nil
	}
	return value, nil
}

// SetDingTalkTaskNotificationsEnabled persists the task-notice switch in custom/conf/colaflow.ini.
func SetDingTalkTaskNotificationsEnabled(enabled bool) error {
	colaflowConfigMu.Lock()
	defer colaflowConfigMu.Unlock()

	cfg, err := NewConfigProviderFromFile(filepath.Join(CustomPath, colaflowConfigDir, colaflowConfigFile))
	if err != nil {
		return err
	}
	cfg.Section(colaflowNoticeSection).Key(colaflowDingTalkTaskNoticeKey).SetValue(strconv.FormatBool(enabled))
	return cfg.Save()
}
