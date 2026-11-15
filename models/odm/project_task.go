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

	TaskCode  string `xorm:"VARCHAR(64) UNIQUE NOT NULL"`
	TaskTitle string `xorm:"VARCHAR(255) NOT NULL"`
	TaskType  string `xorm:"VARCHAR(30) NOT NULL INDEX"`

	// Business context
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

	DueAt       time.Time `xorm:"DATETIME"`
	CompletedAt time.Time `xorm:"DATETIME"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	// Display-only field.
	AssigneeName string `xorm:"-"`
}

func (ProjectTask) TableName() string {
	return "odm_project_task"
}

func init() {
	db.RegisterModel(new(ProjectTask))
}
