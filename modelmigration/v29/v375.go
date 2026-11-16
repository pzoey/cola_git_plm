// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"
	"gitea.dev/modules/log"

	"xorm.io/xorm"
)

// projectTaskV375 is a partial mapping of odm_project_task.
// TableName is required: a type named ProjectTask would otherwise
// sync the leftover project_task table created by v372.
type projectTaskV375 struct {
	ProjectID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
}

func (projectTaskV375) TableName() string {
	return "odm_project_task"
}

type projectTaskIssueV375 struct {
	ID int64 `xorm:"pk autoincr"`

	TaskID  int64 `xorm:"NOT NULL INDEX UNIQUE(project_task_issue)"`
	IssueID int64 `xorm:"NOT NULL UNIQUE UNIQUE(project_task_issue)"`

	CreatedBy int64     `xorm:"NOT NULL INDEX"`
	CreatedAt time.Time `xorm:"created"`
}

func (projectTaskIssueV375) TableName() string {
	return "odm_project_task_issue"
}

type unmappedProjectTaskV375 struct {
	ID               int64  `xorm:"id"`
	TaskCode         string `xorm:"task_code"`
	TaskTitle        string `xorm:"task_title"`
	TaskType         string `xorm:"task_type"`
	BusinessType     string `xorm:"business_type"`
	BusinessID       int64  `xorm:"business_id"`
	ProductID        int64  `xorm:"product_id"`
	ProductVersionID int64  `xorm:"product_version_id"`
}

func (unmappedProjectTaskV375) TableName() string {
	return "odm_project_task"
}

// AddODMProjectTaskProjectIDAndIssueLink adds project_id to odm_project_task
// and creates the task-issue link table. Historical project ownership is
// backfilled only when business_type is project and the project row exists.
func AddODMProjectTaskProjectIDAndIssueLink(ctx context.Context, x base.EngineMigration) error {
	exists, err := x.IsTableExist("odm_project_task")
	if err != nil {
		return fmt.Errorf("检查 odm_project_task 是否存在失败: %w", err)
	}
	if exists {
		_, err = x.SyncWithOptions(xorm.SyncOptions{
			IgnoreConstrains:  true,
			IgnoreDropIndices: true,
		}, new(projectTaskV375))
		if err != nil {
			return fmt.Errorf("为 odm_project_task 增加 project_id 失败: %w", err)
		}
		if err := backfillODMProjectTaskProjectID(ctx, x); err != nil {
			return err
		}
	} else {
		log.Info("odm_project_task 尚不存在，跳过 project_id 列添加与历史回填")
	}

	// New table: create unique indexes. Do not use IgnoreConstrains here.
	_, err = x.SyncWithOptions(xorm.SyncOptions{
		IgnoreDropIndices: true,
	}, new(projectTaskIssueV375))
	if err != nil {
		return fmt.Errorf("创建 odm_project_task_issue 失败: %w", err)
	}
	return nil
}

func backfillODMProjectTaskProjectID(ctx context.Context, x base.EngineMigration) error {
	projectTableExists, err := x.IsTableExist("odm_project")
	if err != nil {
		return fmt.Errorf("检查 odm_project 是否存在失败: %w", err)
	}
	if !projectTableExists {
		log.Warn("odm_project 不存在，跳过 project_id 历史回填")
		return nil
	}

	_, err = x.Exec(`
UPDATE odm_project_task
SET project_id = business_id
WHERE business_type = ?
  AND business_id > 0
  AND (project_id = 0 OR project_id IS NULL)
  AND EXISTS (
    SELECT 1 FROM odm_project
    WHERE odm_project.id = odm_project_task.business_id
  )
`, "project")
	if err != nil {
		return fmt.Errorf("回填 odm_project_task.project_id 失败: %w", err)
	}

	unmapped := make([]*unmappedProjectTaskV375, 0)
	err = x.Table("odm_project_task").
		Where("project_id = 0 OR project_id IS NULL").
		Asc("id").
		Find(&unmapped)
	if err != nil {
		return fmt.Errorf("查询无法回填的任务失败: %w", err)
	}

	backfilled, err := x.Table("odm_project_task").Where("project_id > 0").Count(&unmappedProjectTaskV375{})
	if err != nil {
		return fmt.Errorf("统计已回填任务失败: %w", err)
	}

	log.Info("ODM 任务 project_id 回填完成：已映射 %d 条，无法确定归属 %d 条", backfilled, len(unmapped))
	for _, task := range unmapped {
		log.Warn(
			"无法自动回填项目归属的任务: id=%d code=%s title=%q type=%s business_type=%s business_id=%d product_id=%d product_version_id=%d",
			task.ID,
			task.TaskCode,
			task.TaskTitle,
			task.TaskType,
			task.BusinessType,
			task.BusinessID,
			task.ProductID,
			task.ProductVersionID,
		)
	}
	_ = ctx
	return nil
}
