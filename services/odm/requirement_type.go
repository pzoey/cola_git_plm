// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

// A disabled or unconfigured historical type may be retained while editing,
// but can never be newly assigned to another requirement.
func requirementTypeSelectionAllowed(name, previous string, found bool, status string) bool {
	if name == "" {
		return false
	}
	if found && status == "enabled" {
		return true
	}
	return previous != "" && name == previous
}

func ValidateRequirementType(ctx context.Context, name, previous string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return fmt.Errorf("请选择有效的需求类型")
	}
	item, err := odm_model.GetRequirementTypeByName(ctx, name)
	if err != nil {
		return err
	}
	status := ""
	if item != nil {
		status = item.Status
	}
	if !requirementTypeSelectionAllowed(name, strings.TrimSpace(previous), item != nil, status) {
		return fmt.Errorf("需求类型不存在或已停用，请选择后台启用的类型")
	}
	return nil
}

// SaveRequirementType reuses the project-type maintenance pattern. Renaming a
// configured type updates string-based requirement references in one transaction.
// A new type gets a generated stable code; use SaveRequirementTypeWithCode to
// choose it.
func SaveRequirementType(ctx context.Context, id int64, name, description, status string, sortOrder int) error {
	return SaveRequirementTypeWithCode(ctx, id, "", name, description, status, sortOrder)
}

// SaveRequirementTypeWithCode also sets the stable category code on creation.
// The code of an existing type is never changed (SDD §26.1); code is ignored
// on update.
func SaveRequirementTypeWithCode(ctx context.Context, id int64, code, name, description, status string, sortOrder int) error {
	code = strings.TrimSpace(code)
	if id == 0 && code != "" {
		if err := validateCategoryCode(code); err != nil {
			return err
		}
	}
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return fmt.Errorf("需求类型名称须为 1 至 100 字")
	}
	if utf8.RuneCountInString(description) > 1000 {
		return fmt.Errorf("需求类型说明不能超过 1000 字")
	}
	if status != "enabled" && status != "disabled" {
		return fmt.Errorf("需求类型状态不正确")
	}
	if id < 0 {
		return fmt.Errorf("需求类型 ID 无效")
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		var original *odm_model.RequirementType
		if id > 0 {
			var err error
			original, err = odm_model.GetRequirementTypeByID(ctx, id)
			if err != nil {
				return err
			}
		}
		exists, err := db.GetEngine(ctx).Where("name = ? AND id <> ?", name, id).Exist(new(odm_model.RequirementType))
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("需求类型名称已存在")
		}
		if id == 0 && code != "" {
			existing, err := odm_model.GetRequirementTypeByCode(ctx, code)
			if err != nil {
				return err
			}
			if existing != nil {
				return fmt.Errorf("需求分类编码已存在")
			}
		}
		item := &odm_model.RequirementType{ID: id, Code: code, Name: name, Description: description, Status: status, SortOrder: sortOrder}
		if id == 0 {
			_, err = db.GetEngine(ctx).Insert(item)
		} else {
			_, err = db.GetEngine(ctx).ID(id).Cols("name", "description", "status", "sort_order").Update(item)
			if err == nil && original.Name != name {
				_, err = db.GetEngine(ctx).Exec("UPDATE odm_project_requirement SET requirement_type = ? WHERE requirement_type = ?", name, original.Name)
			}
		}
		return err
	})
}
