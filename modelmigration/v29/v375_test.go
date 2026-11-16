// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"testing"
	"time"

	"gitea.dev/modelmigration/migrationtest"

	"github.com/stretchr/testify/require"
)

type projectFixtureV375 struct {
	ID          int64 `xorm:"pk autoincr"`
	ProjectCode string
	ProjectName string
}

func (projectFixtureV375) TableName() string {
	return "odm_project"
}

type projectTaskBeforeV375 struct {
	ID int64 `xorm:"pk autoincr"`

	TaskCode  string `xorm:"VARCHAR(64) UNIQUE NOT NULL"`
	TaskTitle string `xorm:"VARCHAR(255) NOT NULL"`
	TaskType  string `xorm:"VARCHAR(30) NOT NULL"`

	ProductID        int64  `xorm:"NOT NULL DEFAULT 0"`
	ProductVersionID int64  `xorm:"NOT NULL DEFAULT 0"`
	BranchName       string `xorm:"VARCHAR(255)"`

	BusinessType string `xorm:"VARCHAR(50) NOT NULL"`
	BusinessID   int64  `xorm:"NOT NULL DEFAULT 0"`

	InitiatorID int64  `xorm:"NOT NULL"`
	AssigneeID  int64  `xorm:"NOT NULL DEFAULT 0"`
	TaskStatus  string `xorm:"VARCHAR(30) NOT NULL"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (projectTaskBeforeV375) TableName() string {
	return "odm_project_task"
}

type projectTaskAfterV375 struct {
	ID           int64  `xorm:"pk autoincr"`
	TaskCode     string `xorm:"VARCHAR(64) UNIQUE NOT NULL"`
	BusinessType string
	BusinessID   int64
	ProductID    int64
	ProjectID    int64
}

func (projectTaskAfterV375) TableName() string {
	return "odm_project_task"
}

func TestAddODMProjectTaskProjectIDAndIssueLink(t *testing.T) {
	x, cleanup := migrationtest.PrepareTestEnv(t, 0, new(projectFixtureV375), new(projectTaskBeforeV375))
	defer cleanup()
	if x == nil || t.Failed() {
		return
	}

	_, err := x.Insert(
		&projectFixtureV375{ProjectCode: "P-001", ProjectName: "已存在项目"},
		&projectTaskBeforeV375{
			TaskCode:     "ODM-TASK-1",
			TaskTitle:    "归属已存在项目",
			TaskType:     "work",
			BusinessType: "project",
			BusinessID:   1,
			InitiatorID:  1,
			AssigneeID:   1,
			TaskStatus:   "pending",
		},
		&projectTaskBeforeV375{
			TaskCode:     "ODM-TASK-2",
			TaskTitle:    "项目已不存在",
			TaskType:     "work",
			BusinessType: "project",
			BusinessID:   999,
			InitiatorID:  1,
			AssigneeID:   1,
			TaskStatus:   "pending",
		},
		&projectTaskBeforeV375{
			TaskCode:     "ODM-TASK-3",
			TaskTitle:    "仅关联产品",
			TaskType:     "work",
			BusinessType: "product",
			BusinessID:   7,
			ProductID:    7,
			InitiatorID:  1,
			AssigneeID:   1,
			TaskStatus:   "pending",
		},
	)
	require.NoError(t, err)

	for range 2 {
		require.NoError(t, AddODMProjectTaskProjectIDAndIssueLink(t.Context(), x))

		var tasks []projectTaskAfterV375
		require.NoError(t, x.Asc("id").Find(&tasks))
		require.Len(t, tasks, 3)
		require.Equal(t, int64(1), tasks[0].ProjectID)
		require.Equal(t, int64(0), tasks[1].ProjectID)
		require.Equal(t, int64(0), tasks[2].ProjectID)

		exists, err := x.IsTableExist("odm_project_task_issue")
		require.NoError(t, err)
		require.True(t, exists)
	}

	_, err = x.Insert(&projectTaskIssueV375{TaskID: 1, IssueID: 11, CreatedBy: 1})
	require.NoError(t, err)
	_, err = x.Insert(&projectTaskIssueV375{TaskID: 1, IssueID: 12, CreatedBy: 1})
	require.NoError(t, err)
	_, err = x.Insert(&projectTaskIssueV375{TaskID: 2, IssueID: 11, CreatedBy: 1})
	require.Error(t, err)
}
