// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

// ProjectStageConfig is an administrator-maintained sales-project business stage.
type ProjectStageConfig struct {
	ID          int64     `xorm:"pk autoincr"`
	Code        string    `xorm:"VARCHAR(30) NOT NULL UNIQUE"`
	Name        string    `xorm:"VARCHAR(100) NOT NULL"`
	Description string    `xorm:"TEXT"`
	SortOrder   int       `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Enabled     bool      `xorm:"NOT NULL DEFAULT true INDEX"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (ProjectStageConfig) TableName() string { return "odm_project_stage" }

// ProjectStageCondition is a numeric or boolean AND condition for entering a stage.
type ProjectStageCondition struct {
	ID        int64     `xorm:"pk autoincr"`
	StageID   int64     `xorm:"NOT NULL INDEX"`
	FieldKey  string    `xorm:"VARCHAR(64) NOT NULL"`
	Operator  string    `xorm:"VARCHAR(16) NOT NULL"`
	Value     string    `xorm:"VARCHAR(64) NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (ProjectStageCondition) TableName() string { return "odm_project_stage_condition" }

// ProjectStageAdvanceField is a project field collected when advancing into a stage.
type ProjectStageAdvanceField struct {
	ID        int64     `xorm:"pk autoincr"`
	StageID   int64     `xorm:"NOT NULL INDEX"`
	FieldKey  string    `xorm:"VARCHAR(64) NOT NULL"`
	Required  bool      `xorm:"NOT NULL DEFAULT false"`
	HelpText  string    `xorm:"VARCHAR(500)"`
	SortOrder int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (ProjectStageAdvanceField) TableName() string { return "odm_project_stage_advance_field" }

func init() {
	db.RegisterModel(new(ProjectStageConfig))
	db.RegisterModel(new(ProjectStageCondition))
	db.RegisterModel(new(ProjectStageAdvanceField))
}

func ListProjectStageConfigs(ctx context.Context) ([]*ProjectStageConfig, error) {
	items := make([]*ProjectStageConfig, 0)
	err := db.GetEngine(ctx).Asc("sort_order", "id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询机会点阶段配置失败: %w", err)
	}
	return items, nil
}

func GetProjectStageConfigByID(ctx context.Context, id int64) (*ProjectStageConfig, error) {
	if id <= 0 {
		return nil, fmt.Errorf("阶段配置不存在")
	}
	item := new(ProjectStageConfig)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询机会点阶段配置失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("阶段配置不存在")
	}
	return item, nil
}

func GetProjectStageConfigByCode(ctx context.Context, code string) (*ProjectStageConfig, error) {
	item := new(ProjectStageConfig)
	has, err := db.GetEngine(ctx).Where("code = ?", code).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询机会点阶段配置失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("阶段配置不存在")
	}
	return item, nil
}

func CountProjectsByStageCode(ctx context.Context, code string) (int64, error) {
	total, err := db.GetEngine(ctx).Where("project_stage = ?", code).Count(new(Project))
	if err != nil {
		return 0, fmt.Errorf("统计阶段占用机会点失败: %w", err)
	}
	return total, nil
}

func InsertProjectStageConfig(ctx context.Context, item *ProjectStageConfig) error {
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("新增机会点阶段失败: %w", err)
	}
	return nil
}

func UpdateProjectStageConfig(ctx context.Context, item *ProjectStageConfig) error {
	if _, err := db.GetEngine(ctx).ID(item.ID).Cols("name", "description", "sort_order", "enabled", "updated_at").Update(item); err != nil {
		return fmt.Errorf("更新机会点阶段失败: %w", err)
	}
	return nil
}

func DeleteProjectStageConfig(ctx context.Context, id int64) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := db.GetEngine(ctx).Where("stage_id = ?", id).Delete(new(ProjectStageCondition)); err != nil {
			return fmt.Errorf("删除阶段达标条件失败: %w", err)
		}
		if _, err := db.GetEngine(ctx).Where("stage_id = ?", id).Delete(new(ProjectStageAdvanceField)); err != nil {
			return fmt.Errorf("删除阶段推进填写项失败: %w", err)
		}
		if _, err := db.GetEngine(ctx).ID(id).Delete(new(ProjectStageConfig)); err != nil {
			return fmt.Errorf("删除机会点阶段失败: %w", err)
		}
		return nil
	})
}

func ListProjectStageConditions(ctx context.Context, stageID int64) ([]*ProjectStageCondition, error) {
	items := make([]*ProjectStageCondition, 0)
	err := db.GetEngine(ctx).Where("stage_id = ?", stageID).Asc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询阶段达标条件失败: %w", err)
	}
	return items, nil
}

func GetProjectStageCondition(ctx context.Context, stageID, id int64) (*ProjectStageCondition, error) {
	item := new(ProjectStageCondition)
	has, err := db.GetEngine(ctx).Where("id = ? AND stage_id = ?", id, stageID).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("达标条件不存在")
	}
	return item, nil
}

func InsertProjectStageCondition(ctx context.Context, item *ProjectStageCondition) error {
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("新增达标条件失败: %w", err)
	}
	return nil
}

func DeleteProjectStageCondition(ctx context.Context, stageID, id int64) error {
	if _, err := db.GetEngine(ctx).Where("id = ? AND stage_id = ?", id, stageID).Delete(new(ProjectStageCondition)); err != nil {
		return fmt.Errorf("删除达标条件失败: %w", err)
	}
	return nil
}

func ListProjectStageAdvanceFields(ctx context.Context, stageID int64) ([]*ProjectStageAdvanceField, error) {
	items := make([]*ProjectStageAdvanceField, 0)
	err := db.GetEngine(ctx).Where("stage_id = ?", stageID).Asc("sort_order", "id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询阶段推进填写项失败: %w", err)
	}
	return items, nil
}

func GetProjectStageAdvanceField(ctx context.Context, stageID, id int64) (*ProjectStageAdvanceField, error) {
	item := new(ProjectStageAdvanceField)
	has, err := db.GetEngine(ctx).Where("id = ? AND stage_id = ?", id, stageID).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("推进填写项不存在")
	}
	return item, nil
}

func InsertProjectStageAdvanceField(ctx context.Context, item *ProjectStageAdvanceField) error {
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("新增推进填写项失败: %w", err)
	}
	return nil
}

func DeleteProjectStageAdvanceField(ctx context.Context, stageID, id int64) error {
	if _, err := db.GetEngine(ctx).Where("id = ? AND stage_id = ?", id, stageID).Delete(new(ProjectStageAdvanceField)); err != nil {
		return fmt.Errorf("删除推进填写项失败: %w", err)
	}
	return nil
}
