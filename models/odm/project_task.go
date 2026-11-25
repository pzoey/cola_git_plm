package odm

import (
	"time"

	"gitea.dev/models/db"
)

const (
	ProjectTaskTypeApproval = "approval"
	ProjectTaskTypeWork     = "work"

	ProjectTaskStatusPending    = "pending"
	ProjectTaskStatusInProgress = "in_progress"
	ProjectTaskStatusCompleted  = "completed"
	ProjectTaskStatusRejected   = "rejected"
	ProjectTaskStatusCancelled  = "cancelled"
)

// ProjectTask represents a unified ODM business task.
type ProjectTask struct {
	ID int64 `xorm:"pk autoincr"`

	TaskCode           string `xorm:"VARCHAR(64) UNIQUE NOT NULL"`
	TaskTitle          string `xorm:"VARCHAR(255) NOT NULL"`
	Description        string `xorm:"TEXT"`
	WorkGoal           string `xorm:"TEXT"`
	AcceptanceCriteria string `xorm:"TEXT"`
	ResultText         string `xorm:"TEXT"`
	TaskType           string `xorm:"VARCHAR(30) NOT NULL INDEX"`

	// Business context
	// ProjectID is the owning sales opportunity. 0 means not yet mapped.
	ProjectID        int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	LeadID           int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProductID        int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProductVersionID int64  `xorm:"NOT NULL DEFAULT 0 INDEX(task_version_status)"`
	BranchName       string `xorm:"VARCHAR(255)"`

	BusinessType string `xorm:"VARCHAR(50) NOT NULL INDEX"`
	BusinessID   int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`

	// Participants
	InitiatorID int64 `xorm:"NOT NULL INDEX"`
	AssigneeID  int64 `xorm:"NOT NULL DEFAULT 0 INDEX(task_assignee_status)"`

	// Task state
	TaskStatus string `xorm:"VARCHAR(30) NOT NULL INDEX(task_version_status)"`

	// Optional external OA workflow instance reference.
	WorkflowInstanceID string `xorm:"VARCHAR(100)"`

	StartedAt   time.Time `xorm:"DATETIME"`
	DueAt       time.Time `xorm:"DATETIME"`
	CompletedAt time.Time `xorm:"DATETIME"`

	IsApproved bool `xorm:"NOT NULL DEFAULT true"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	// Display-only field.
	AssigneeName string `xorm:"-"`
}

func (ProjectTask) TableName() string {
	return "odm_project_task"
}

// ProjectTaskIssue links one Gitea Issue to one ODM project task.
// An Issue can belong to only one task.
type ProjectTaskIssue struct {
	ID int64 `xorm:"pk autoincr"`

	TaskID  int64 `xorm:"NOT NULL INDEX UNIQUE(project_task_issue)"`
	IssueID int64 `xorm:"NOT NULL UNIQUE UNIQUE(project_task_issue)"`

	CreatedBy int64     `xorm:"NOT NULL INDEX"`
	CreatedAt time.Time `xorm:"created"`
}

func (ProjectTaskIssue) TableName() string {
	return "odm_project_task_issue"
}

func init() {
	db.RegisterModel(new(ProjectTask))
	db.RegisterModel(new(ProjectTaskIssue))
}
