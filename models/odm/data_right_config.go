// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"

	"xorm.io/builder"
)

// Data visibility scopes. They are mutually exclusive access strategies, not
// user levels: one object is configured with exactly one of them.
const (
	DataVisibilityManagement = "management"
	DataVisibilityTeam       = "team"
	DataVisibilityDepartment = "department"
	DataVisibilityAll        = "all"
)

// DataVisibilityOptions is the ordered list used by the admin page.
var DataVisibilityOptions = []string{
	DataVisibilityManagement,
	DataVisibilityTeam,
	DataVisibilityDepartment,
	DataVisibilityAll,
}

func IsValidDataVisibility(visibility string) bool {
	switch visibility {
	case DataVisibilityManagement, DataVisibilityTeam, DataVisibilityDepartment, DataVisibilityAll:
		return true
	}
	return false
}

func DataVisibilityName(visibility string) string {
	switch visibility {
	case DataVisibilityManagement:
		return "管理层可见"
	case DataVisibilityTeam:
		return "团队成员可见"
	case DataVisibilityDepartment:
		return "部门可见"
	case DataVisibilityAll:
		return "全员可见"
	}
	return visibility
}

// DataRightConfig is the effective, administrator-maintained data visibility
// configuration of one main business object. Sub objects inherit their main
// object's row and never own one, so object_code is unique and the service
// rejects sub object codes before writing.
type DataRightConfig struct {
	ID int64 `xorm:"pk autoincr"`

	ObjectCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`

	Visibility string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'all'"`
	Enabled    bool   `xorm:"NOT NULL DEFAULT true"`

	UpdatedBy int64 `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (DataRightConfig) TableName() string { return "odm_data_right_config" }

func init() {
	db.RegisterModel(new(DataRightConfig))
}

// GetDataRightConfigByObjectCode returns the configuration row of a main
// object, or (nil, nil) when the object has no configuration yet.
func GetDataRightConfigByObjectCode(ctx context.Context, objectCode string) (*DataRightConfig, error) {
	if objectCode == "" {
		return nil, nil
	}
	row, exists, err := db.Get[DataRightConfig](ctx, builder.Eq{"object_code": objectCode})
	if err != nil {
		return nil, fmt.Errorf("查询数据权限配置失败: %w", err)
	}
	if !exists {
		return nil, nil
	}
	return row, nil
}

// ListDataRightConfigs returns every configuration row ordered by the
// registration order of the object it belongs to.
func ListDataRightConfigs(ctx context.Context) ([]*DataRightConfig, error) {
	rows := make([]*DataRightConfig, 0, 64)
	if err := db.GetEngine(ctx).OrderBy("object_code ASC, id ASC").Find(&rows); err != nil {
		return nil, fmt.Errorf("查询数据权限配置失败: %w", err)
	}
	return rows, nil
}
