package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
)

func AddODMProjectTask(_ context.Context, x base.EngineMigration) error {
	type ProjectTask struct {
		ID int64 `xorm:"pk autoincr"`

		TaskCode  string `xorm:"VARCHAR(64) UNIQUE NOT NULL"`
		TaskTitle string `xorm:"VARCHAR(255) NOT NULL"`
		TaskType  string `xorm:"VARCHAR(30) NOT NULL INDEX"`

		ProductID        int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
		ProductVersionID int64  `xorm:"NOT NULL DEFAULT 0 INDEX(task_version_status)"`
		BranchName       string `xorm:"VARCHAR(255)"`

		BusinessType string `xorm:"VARCHAR(50) NOT NULL INDEX"`
		BusinessID   int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`

		InitiatorID int64 `xorm:"NOT NULL INDEX"`
		AssigneeID  int64 `xorm:"NOT NULL DEFAULT 0 INDEX(task_assignee_status)"`

		TaskStatus string `xorm:"VARCHAR(30) NOT NULL INDEX(task_version_status)"`

		WorkflowInstanceID string `xorm:"VARCHAR(100)"`

		DueAt       time.Time `xorm:"DATETIME"`
		CompletedAt time.Time `xorm:"DATETIME"`

		CreatedAt time.Time `xorm:"created"`
		UpdatedAt time.Time `xorm:"updated"`
	}

	return x.Sync(&ProjectTask{})
}
