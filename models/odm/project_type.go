// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

// ProjectType is an enterprise-maintained classification, independent of stage.
type ProjectType struct {
	ID        int64     `xorm:"pk autoincr"`
	Name      string    `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Status    string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled'"`
	SortOrder int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (ProjectType) TableName() string { return "odm_project_type" }

func init() { db.RegisterModel(new(ProjectType)) }

func ListProjectTypes(ctx context.Context) ([]*ProjectType, error) {
	items := make([]*ProjectType, 0)
	err := db.GetEngine(ctx).Asc("sort_order", "id").Find(&items)
	return items, err
}

func GetProjectTypeByID(ctx context.Context, id int64) (*ProjectType, error) {
	item := new(ProjectType)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, err
	}
	if !has || id <= 0 {
		return nil, fmt.Errorf("机会点类型不存在")
	}
	return item, nil
}
