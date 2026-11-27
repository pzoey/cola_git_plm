// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

// categoryCodePattern is shared by requirement and task category codes.
var categoryCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,63}$`)

func validateCategoryCode(code string) error {
	if !categoryCodePattern.MatchString(code) {
		return fmt.Errorf("分类编码须以小写字母开头，只含小写字母、数字和下划线，长度 2 至 64")
	}
	return nil
}

// TaskTypeInput is the admin form of a task category.
type TaskTypeInput struct {
	ID          int64
	Code        string
	Name        string
	Description string
	Enabled     bool
	SortOrder   int
	OperatorID  int64
}

// SaveTaskType creates or updates a task category. The code is set on
// creation and never changed. Types are never deleted, only disabled; the
// approval configuration columns of SDD §15.3.1 are kept at their defaults
// until the task and approval work (T04, T13) uses them.
func SaveTaskType(ctx context.Context, input TaskTypeInput) error {
	input.Code = strings.TrimSpace(input.Code)
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if input.Name == "" || utf8.RuneCountInString(input.Name) > 100 {
		return fmt.Errorf("任务分类名称须为 1 至 100 字")
	}
	if utf8.RuneCountInString(input.Description) > 500 {
		return fmt.Errorf("任务分类说明不能超过 500 字")
	}
	if input.ID < 0 {
		return fmt.Errorf("任务分类 ID 无效")
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		if input.ID == 0 {
			if err := validateCategoryCode(input.Code); err != nil {
				return err
			}
			existing, err := odm_model.GetTaskTypeByCode(ctx, input.Code)
			if err != nil {
				return err
			}
			if existing != nil {
				return fmt.Errorf("任务分类编码已存在")
			}
			_, err = db.GetEngine(ctx).Insert(&odm_model.TaskType{
				Code: input.Code, Name: input.Name, Description: input.Description, Enabled: input.Enabled,
				SortOrder: input.SortOrder, ApprovalTrigger: odm_model.TaskTypeApprovalTriggerNone,
				CreatedBy: input.OperatorID, UpdatedBy: input.OperatorID,
			})
			return err
		}
		if _, err := odm_model.GetTaskTypeByID(ctx, input.ID); err != nil {
			return err
		}
		_, err := db.GetEngine(ctx).ID(input.ID).Cols("name", "description", "enabled", "sort_order", "updated_by").
			Update(&odm_model.TaskType{Name: input.Name, Description: input.Description, Enabled: input.Enabled,
				SortOrder: input.SortOrder, UpdatedBy: input.OperatorID})
		return err
	})
}
