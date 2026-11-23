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

func SaveRequirementFollowupType(ctx context.Context, id int64, name, description, status string, sortOrder int) error {
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return fmt.Errorf("跟进类型名称须为 1 至 100 字")
	}
	if utf8.RuneCountInString(description) > 1000 {
		return fmt.Errorf("跟进类型说明不能超过 1000 字")
	}
	if status != "enabled" && status != "disabled" {
		return fmt.Errorf("跟进类型状态不正确")
	}
	if id < 0 {
		return fmt.Errorf("跟进类型 ID 无效")
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		if id > 0 {
			if _, err := odm_model.GetRequirementFollowupTypeByID(ctx, id); err != nil {
				return err
			}
		}
		exists, err := db.GetEngine(ctx).Where("name = ? AND id <> ?", name, id).Exist(new(odm_model.RequirementFollowupType))
		if err != nil {
			return err
		}
		if exists {
			return fmt.Errorf("跟进类型名称已存在")
		}
		item := &odm_model.RequirementFollowupType{ID: id, Name: name, Description: description, Status: status, SortOrder: sortOrder}
		if id == 0 {
			_, err = db.GetEngine(ctx).Insert(item)
		} else {
			_, err = db.GetEngine(ctx).ID(id).Cols("name", "description", "status", "sort_order").Update(item)
		}
		return err
	})
}
