// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

// RequirementType is an administrator-maintained classification.
// ProjectRequirement.RequirementType stores its name for legacy compatibility.
type RequirementType struct {
	ID          int64     `xorm:"pk autoincr"`
	Name        string    `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Description string    `xorm:"TEXT"`
	Status      string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled'"`
	SortOrder   int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (RequirementType) TableName() string { return "odm_requirement_type" }

func init() { db.RegisterModel(new(RequirementType)) }

func ListRequirementTypes(ctx context.Context) ([]*RequirementType, error) {
	items := make([]*RequirementType, 0)
	err := db.GetEngine(ctx).Asc("sort_order", "id").Find(&items)
	return items, err
}

func GetRequirementTypeByID(ctx context.Context, id int64) (*RequirementType, error) {
	if id <= 0 {
		return nil, fmt.Errorf("需求类型 ID 无效")
	}
	item := new(RequirementType)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("需求类型不存在")
	}
	return item, nil
}

func GetRequirementTypeByName(ctx context.Context, name string) (*RequirementType, error) {
	item := new(RequirementType)
	has, err := db.GetEngine(ctx).Where("name = ?", name).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, nil
	}
	return item, nil
}
