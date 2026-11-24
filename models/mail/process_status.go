// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package mail

const (
	ProcessPending    = "pending"
	ProcessProcessing = "processing"
	ProcessProcessed  = "processed"
	ProcessIgnored    = "ignored"
	ProcessFailed     = "failed"
)

type ProcessStatusOption struct {
	Value string
	Label string
}

func ProcessStatuses() []ProcessStatusOption {
	return []ProcessStatusOption{
		{ProcessPending, "待处理"},
		{ProcessProcessing, "处理中"},
		{ProcessProcessed, "已处理"},
		{ProcessIgnored, "无需处理"},
		{ProcessFailed, "处理失败"},
	}
}

func IsValidProcessStatus(status string) bool {
	for _, option := range ProcessStatuses() {
		if option.Value == status {
			return true
		}
	}
	return false
}

func CanChangeProcessStatus(from, to string) bool {
	switch from {
	case ProcessPending:
		return to == ProcessProcessing || to == ProcessProcessed || to == ProcessIgnored
	case ProcessProcessing:
		return to == ProcessProcessed || to == ProcessPending || to == ProcessFailed
	case ProcessFailed:
		return to == ProcessPending || to == ProcessProcessing
	case ProcessProcessed, ProcessIgnored:
		return to == ProcessPending
	}
	return false
}

func (m *Message) ProcessStatusLabel() string {
	for _, option := range ProcessStatuses() {
		if option.Value == m.ProcessStatus {
			return option.Label
		}
	}
	return "未知状态"
}

func (m *Message) ProcessStatusOptions() []ProcessStatusOption {
	var options []ProcessStatusOption
	for _, option := range ProcessStatuses() {
		if CanChangeProcessStatus(m.ProcessStatus, option.Value) {
			options = append(options, option)
		}
	}
	return options
}
