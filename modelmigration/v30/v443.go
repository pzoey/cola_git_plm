// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"
	"strings"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type projectProductCategoriesV443 struct {
	ID                int64  `xorm:"pk autoincr"`
	ProductCategories string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
}

func (projectProductCategoriesV443) TableName() string { return "odm_project" }

type leadProductCategoryV443 struct {
	ProjectID       int64  `xorm:"INDEX"`
	ProductCategory string `xorm:"VARCHAR(50) NOT NULL DEFAULT ''"`
}

func (leadProductCategoryV443) TableName() string { return "odm_lead" }

// AddODMProjectProductCategories stores the product categories of an
// opportunity on odm_project. Existing opportunities are backfilled from the
// distinct non-empty categories of their leads; an opportunity with no such
// lead stays empty.
func AddODMProjectProductCategories(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(projectProductCategoriesV443)); err != nil {
		return fmt.Errorf("同步机会点产品品类列失败: %w", err)
	}
	var rows []leadProductCategoryV443
	if err := x.Table("odm_lead").Where("project_id > 0 AND product_category <> ''").Find(&rows); err != nil {
		return fmt.Errorf("读取线索品类失败: %w", err)
	}
	joined := map[int64][]string{}
	seen := map[int64]map[string]bool{}
	for _, row := range rows {
		category := strings.TrimSpace(row.ProductCategory)
		if category == "" {
			continue
		}
		if seen[row.ProjectID] == nil {
			seen[row.ProjectID] = map[string]bool{}
		}
		if seen[row.ProjectID][category] {
			continue
		}
		seen[row.ProjectID][category] = true
		joined[row.ProjectID] = append(joined[row.ProjectID], category)
	}
	for id, categories := range joined {
		value := strings.Join(categories, ",")
		if _, err := x.Exec("UPDATE odm_project SET product_categories = ? WHERE id = ?", value, id); err != nil {
			return fmt.Errorf("回填机会点 %d 产品品类失败: %w", id, err)
		}
	}
	return nil
}
