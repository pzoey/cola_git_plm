// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"gitea.dev/models/db"
)

// RequirementType is an administrator-maintained classification and the
// requirement category of the schema framework (PRD §24.2, SDD §26.1).
// ProjectRequirement.RequirementType stores its name for legacy compatibility.
// ID is the stable category ID used by schema definitions; Code is the stable
// business code and is not changed after creation.
type RequirementType struct {
	ID          int64  `xorm:"pk autoincr"`
	Code        string `xorm:"VARCHAR(64) NOT NULL DEFAULT '' UNIQUE"`
	Name        string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Description string `xorm:"TEXT"`
	Status      string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled'"`
	SortOrder   int    `xorm:"NOT NULL DEFAULT 0"`
	// ActiveSchemaVersion is the schema version used by new requirements of
	// this category; 0 means no schema is active yet.
	ActiveSchemaVersion int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt           time.Time `xorm:"created"`
	UpdatedAt           time.Time `xorm:"updated"`
}

func (RequirementType) TableName() string { return "odm_requirement_type" }

// BeforeInsert gives rows inserted without a code (tests, legacy callers) a
// unique generated code so the UNIQUE(code) index never sees duplicates.
func (t *RequirementType) BeforeInsert() {
	if t.Code == "" {
		t.Code = NewGeneratedCategoryCode("reqt")
	}
}

// NewGeneratedCategoryCode returns a unique lowercase code such as reqt_m1x2y3.
func NewGeneratedCategoryCode(prefix string) string {
	return prefix + "_" + strconv.FormatInt(time.Now().UnixNano(), 36)
}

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

// GetRequirementTypeByCode returns nil, nil when no type has the code.
func GetRequirementTypeByCode(ctx context.Context, code string) (*RequirementType, error) {
	item := new(RequirementType)
	has, err := db.GetEngine(ctx).Where("code = ?", code).Get(item)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, nil
	}
	return item, nil
}
