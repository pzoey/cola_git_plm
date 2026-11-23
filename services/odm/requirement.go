// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
)

type RequirementInput struct {
	CustomerID         int64
	ProjectID          int64
	ProductVersionID   int64
	Title              string
	Description        string
	DescriptionFormat  string
	ExpectedResult     string
	AcceptanceCriteria string
	RequirementType    string
	OwnerID            int64
	CreatedBy          int64
}

func CreateRequirement(ctx context.Context, input RequirementInput) (*odm_model.ProjectRequirement, error) {
	if err := normalizeRequirementDescription(&input); err != nil {
		return nil, err
	}
	if err := ValidateRequirementType(ctx, input.RequirementType, ""); err != nil {
		return nil, err
	}
	if err := validateRequirementInput(ctx, input, 0, 0); err != nil {
		return nil, err
	}
	input.Title = strings.TrimSpace(input.Title)
	input.Description = strings.TrimSpace(input.Description)
	input.ExpectedResult = strings.TrimSpace(input.ExpectedResult)
	input.AcceptanceCriteria = strings.TrimSpace(input.AcceptanceCriteria)
	input.RequirementType = strings.TrimSpace(input.RequirementType)
	if input.CustomerID <= 0 {
		return nil, fmt.Errorf("请选择客户")
	}
	if input.Title == "" {
		return nil, fmt.Errorf("需求标题不能为空")
	}
	if input.OwnerID <= 0 || input.CreatedBy <= 0 {
		return nil, fmt.Errorf("需求负责人不正确")
	}
	if _, err := odm_model.GetCustomerByID(ctx, input.CustomerID); err != nil {
		return nil, fmt.Errorf("客户无效：%w", err)
	}
	if input.ProjectID > 0 {
		if _, err := odm_model.GetProjectByID(ctx, input.ProjectID); err != nil {
			return nil, fmt.Errorf("项目无效：%w", err)
		}
		if input.ProductVersionID > 0 {
			return nil, fmt.Errorf("项目需求继承项目产品范围，不能单独指定产品版本")
		}
	}
	item := &odm_model.ProjectRequirement{
		RequirementCode: fmt.Sprintf("REQ-%d", time.Now().UnixNano()),
		CustomerID:      input.CustomerID, ProjectID: input.ProjectID, ProductVersionID: input.ProductVersionID,
		Title: input.Title, Description: input.Description, DescriptionFormat: input.DescriptionFormat, ExpectedResult: input.ExpectedResult,
		AcceptanceCriteria: input.AcceptanceCriteria, RequirementType: input.RequirementType,
		OwnerID: input.OwnerID, Status: odm_model.RequirementStatusOpen,
		InternalReviewStatus: "not_started", CustomerConfirmStatus: "unconfirmed", CreatedBy: input.CreatedBy,
	}
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return nil, fmt.Errorf("创建需求失败：%w", err)
	}
	return item, nil
}

func AddRequirementFollowup(ctx context.Context, requirementID, actorID, followupTypeID int64, contactedAt, contactPerson, content, nextStep, statusAfter string) error {
	content = strings.TrimSpace(content)
	if content == "" {
		return fmt.Errorf("跟进内容不能为空")
	}
	if actorID <= 0 {
		return fmt.Errorf("当前用户无效")
	}
	if statusAfter != odm_model.RequirementStatusOpen && statusAfter != odm_model.RequirementStatusActive && statusAfter != odm_model.RequirementStatusClosed {
		return fmt.Errorf("跟进后状态不正确")
	}
	at := time.Now()
	if strings.TrimSpace(contactedAt) != "" {
		parsed, err := time.ParseInLocation("2006-01-02T15:04", contactedAt, time.Local)
		if err != nil {
			return fmt.Errorf("沟通时间格式不正确")
		}
		at = parsed
	}

	return db.WithTx(ctx, func(ctx context.Context) error {
		item, err := odm_model.GetProjectRequirementByID(ctx, requirementID)
		if err != nil {
			return err
		}
		if item.Status == odm_model.RequirementStatusClosed && statusAfter != odm_model.RequirementStatusClosed {
			return fmt.Errorf("已关闭需求不提供常规重新打开操作")
		}
		followupType, err := odm_model.GetRequirementFollowupTypeByID(ctx, followupTypeID)
		if err != nil {
			return err
		}
		if followupType.Status != "enabled" {
			return fmt.Errorf("该需求跟进类型已停用，请选择启用的类型")
		}
		record := &odm_model.RequirementFollowup{
			RequirementID: requirementID, ContactedAt: at, ContactPerson: strings.TrimSpace(contactPerson),
			Content: content, NextStep: strings.TrimSpace(nextStep), FollowupTypeID: followupType.ID,
			FollowupTypeName: followupType.Name, StatusBefore: item.Status, StatusAfter: statusAfter, CreatedBy: actorID,
		}
		if _, err := db.GetEngine(ctx).Insert(record); err != nil {
			return fmt.Errorf("保存需求跟进失败：%w", err)
		}
		if item.Status != statusAfter {
			affected, err := db.GetEngine(ctx).ID(requirementID).Where("status = ?", item.Status).Cols("status").Update(&odm_model.ProjectRequirement{Status: statusAfter})
			if err != nil {
				return fmt.Errorf("更新需求状态失败：%w", err)
			}
			if affected != 1 {
				return fmt.Errorf("需求状态已被其他跟进更新，请刷新页面后重试")
			}
		}
		return nil
	})
}
