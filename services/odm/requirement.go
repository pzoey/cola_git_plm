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
	CustomerID           int64
	ProjectID            int64
	ProductVersionID     int64
	Title                string
	Description          string
	DescriptionFormat    string
	ExpectedResult       string
	AcceptanceCriteria   string
	RequirementType      string
	OwnerID              int64
	CreatedBy            int64
	SourceType           string
	SourceMailMessageID  int64
	SourceNote           string
	BrandID              int64
	BrandPositionNote    string
	ProductCategory      string
	ProductForm          string
	CapacitySpec         string
	Texture              string
	Color                string
	Efficacy             string
	IngredientPreference string
	Packaging            string
	TargetMarket         string
	TargetConsumer       string
	SalesChannel         string
	CompetitorBenchmark  string
	UsageScenario        string
	LaunchMilestone      string
	MarketingSupport     string
	WhyChangeSupplier    string
	DecisionFocus        string
	BusinessChallenge    string
	WhyChooseUs          string
	DecisionProcess      string
	// SubmitToken is the rendered form token; it makes a double submit a single
	// approval instance.
	SubmitToken string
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
			return nil, fmt.Errorf("机会点无效：%w", err)
		}
	}
	sourceType := strings.TrimSpace(input.SourceType)
	if sourceType == "" {
		sourceType = odm_model.RequirementSourceManual
	}
	if !odm_model.IsValidRequirementSource(sourceType) {
		return nil, fmt.Errorf("需求来源不正确")
	}
	if sourceType != odm_model.RequirementSourceMail {
		input.SourceMailMessageID = 0
	} else if input.SourceMailMessageID <= 0 {
		return nil, fmt.Errorf("邮件来源缺少原始邮件")
	}
	initiator, err := approvalInitiatorOf(ctx, input.CreatedBy)
	if err != nil {
		return nil, err
	}

	item := new(odm_model.ProjectRequirement)
	result, err := CreateBusinessWithApproval(ctx, ApprovalCreateRequest{
		BusinessType: "requirement",
		Title:        input.Title,
		Initiator:    initiator,
		SubmitToken:  input.SubmitToken,
		Store: func(ctx context.Context, pending bool) (int64, string, error) {
			requirement := &odm_model.ProjectRequirement{
				RequirementCode: fmt.Sprintf("REQ-%d", time.Now().UnixNano()),
				CustomerID:      input.CustomerID, ProjectID: input.ProjectID, ProductVersionID: input.ProductVersionID,
				Title: input.Title, Description: input.Description, DescriptionFormat: input.DescriptionFormat, ExpectedResult: input.ExpectedResult,
				AcceptanceCriteria: input.AcceptanceCriteria, RequirementType: input.RequirementType,
				OwnerID: input.OwnerID, Status: odm_model.RequirementStatusOpen,
				InternalReviewStatus: "not_started", CustomerConfirmStatus: "unconfirmed",
				SourceType: sourceType, SourceMailMessageID: input.SourceMailMessageID, SourceNote: strings.TrimSpace(input.SourceNote),
				BrandID: input.BrandID, BrandPositionNote: strings.TrimSpace(input.BrandPositionNote),
				ProductCategory: strings.TrimSpace(input.ProductCategory), ProductForm: strings.TrimSpace(input.ProductForm),
				CapacitySpec: strings.TrimSpace(input.CapacitySpec), Texture: strings.TrimSpace(input.Texture),
				Color: strings.TrimSpace(input.Color), Efficacy: strings.TrimSpace(input.Efficacy),
				IngredientPreference: strings.TrimSpace(input.IngredientPreference), Packaging: strings.TrimSpace(input.Packaging),
				TargetMarket: strings.TrimSpace(input.TargetMarket), TargetConsumer: strings.TrimSpace(input.TargetConsumer),
				SalesChannel: strings.TrimSpace(input.SalesChannel), CompetitorBenchmark: strings.TrimSpace(input.CompetitorBenchmark),
				UsageScenario: strings.TrimSpace(input.UsageScenario), LaunchMilestone: strings.TrimSpace(input.LaunchMilestone),
				MarketingSupport: strings.TrimSpace(input.MarketingSupport), WhyChangeSupplier: strings.TrimSpace(input.WhyChangeSupplier),
				DecisionFocus: strings.TrimSpace(input.DecisionFocus), BusinessChallenge: strings.TrimSpace(input.BusinessChallenge),
				WhyChooseUs: strings.TrimSpace(input.WhyChooseUs), DecisionProcess: strings.TrimSpace(input.DecisionProcess),
				IsApproved: !pending,
				CreatedBy:  input.CreatedBy,
			}
			if _, err := db.GetEngine(ctx).Insert(requirement); err != nil {
				return 0, "", fmt.Errorf("创建需求失败：%w", err)
			}
			*item = *requirement
			return requirement.ID, requirement.Title, nil
		},
	})
	if err != nil {
		return nil, err
	}
	if item.ID == 0 && result != nil && result.BusinessID > 0 {
		if loaded, loadErr := odm_model.GetProjectRequirementByID(ctx, result.BusinessID); loadErr == nil {
			item = loaded
		}
	}
	return item, nil
}

func AddRequirementFollowup(ctx context.Context, requirementID, actorID, followupTypeID int64, contactedAt, contactPerson, content, nextStep, statusAfter string) error {
	return addRequirementFollowup(ctx, requirementID, actorID, followupTypeID, contactedAt, contactPerson, content, nextStep, statusAfter, 0)
}

func addRequirementFollowup(ctx context.Context, requirementID, actorID, followupTypeID int64, contactedAt, contactPerson, content, nextStep, statusAfter string, sourceMailMessageID int64) error {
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
			FollowupTypeName: followupType.Name, StatusBefore: item.Status, StatusAfter: statusAfter,
			SourceMailMessageID: sourceMailMessageID, CreatedBy: actorID,
		}
		if _, err := db.GetEngine(ctx).Insert(record); err != nil {
			return fmt.Errorf("保存需求跟进失败：%w", err)
		}
		affected, err := db.GetEngine(ctx).ID(requirementID).Where("status = ?", item.Status).
			Cols("status", "updated_at").Update(&odm_model.ProjectRequirement{Status: statusAfter, UpdatedAt: time.Now()})
		if err != nil {
			return fmt.Errorf("更新需求状态失败：%w", err)
		}
		if affected != 1 {
			return fmt.Errorf("需求状态已被其他跟进更新，请刷新页面后重试")
		}
		return nil
	})
}

func validateRequirementCommercialFields(ctx context.Context, input RequirementInput) error {
	if !odm_model.IsValidProductCategory(input.ProductCategory) {
		return fmt.Errorf("产品品类不正确")
	}
	if input.BrandID < 0 {
		return fmt.Errorf("品牌参数不正确")
	}
	if input.BrandID == 0 {
		return nil
	}
	if input.CustomerID <= 0 {
		return fmt.Errorf("请先选择客户")
	}
	brand, err := odm_model.GetBrandByID(ctx, input.BrandID)
	if err != nil {
		return fmt.Errorf("品牌不存在")
	}
	if brand.CustomerID != input.CustomerID {
		return fmt.Errorf("所选品牌不属于该需求的客户")
	}
	return nil
}
