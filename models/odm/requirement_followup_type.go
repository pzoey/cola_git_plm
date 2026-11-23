// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

type RequirementFollowupType struct {
	ID          int64     `xorm:"pk autoincr"`
	Name        string    `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Description string    `xorm:"TEXT"`
	Status      string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled'"`
	SortOrder   int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (RequirementFollowupType) TableName() string { return "odm_requirement_followup_type" }

func init() { db.RegisterModel(new(RequirementFollowupType)) }

func ListRequirementFollowupTypes(ctx context.Context, enabledOnly bool) ([]*RequirementFollowupType, error) {
	items := make([]*RequirementFollowupType, 0)
	engine := db.GetEngine(ctx).Asc("sort_order", "id")
	if enabledOnly {
		engine = engine.Where("status = ?", "enabled")
	}
	err := engine.Find(&items)
	return items, err
}

func GetRequirementFollowupTypeByID(ctx context.Context, id int64) (*RequirementFollowupType, error) {
	if id <= 0 {
		return nil, fmt.Errorf("需求跟进类型无效")
	}
	item := new(RequirementFollowupType)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, fmt.Errorf("需求跟进类型不存在")
	}
	return item, nil
}
