// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// ResolveBusinessOwner accepts the same username used by existing project forms.
// An inactive historical owner may be retained, but cannot be newly assigned.
func ResolveBusinessOwner(ctx context.Context, name string, fallback, previous int64) (int64, error) {
	name = strings.TrimSpace(name)
	var owner *user_model.User
	var err error
	if name == "" {
		owner, err = user_model.GetUserByID(ctx, fallback)
	} else {
		owner, err = user_model.GetUserByName(ctx, name)
	}
	if err != nil {
		return 0, fmt.Errorf("负责人不存在")
	}
	if owner.IsOrganization() || ((!owner.IsActive || owner.ProhibitLogin) && owner.ID != previous) {
		return 0, fmt.Errorf("请选择有效的系统用户作为负责人")
	}
	return owner.ID, nil
}

func EnsureCanReadRequirement(ctx context.Context, doer *user_model.User, item *odm_model.ProjectRequirement) error {
	if doer == nil || item == nil {
		return fmt.Errorf("无权访问该需求")
	}
	// 需求对象已在统一数据权限服务里注册了解析器（关联机会点时按机会点团队，
	// 否则按负责人/创建人），这里直接复用，避免两处规则逐渐分叉。
	return EnsureCanReadData(ctx, doer, "requirement", item.ID)
}

// UpdateRequirement edits content and responsibility without rewriting its source.
func UpdateRequirement(ctx context.Context, doer *user_model.User, id int64, input RequirementInput) error {
	if err := EnsureBusinessWritable(ctx, "requirement", id); err != nil {
		return err
	}
	item, err := odm_model.GetProjectRequirementByID(ctx, id)
	if err != nil {
		return err
	}
	if err := EnsureCanReadRequirement(ctx, doer, item); err != nil {
		return err
	}
	if err := normalizeRequirementDescription(&input); err != nil {
		return err
	}
	input.CustomerID, input.ProjectID = item.CustomerID, item.ProjectID
	if err := ValidateRequirementType(ctx, input.RequirementType, item.RequirementType); err != nil {
		return err
	}
	if err := validateRequirementInput(ctx, input, item.OwnerID, item.ProductVersionID); err != nil {
		return err
	}
	if input.ProductVersionID != item.ProductVersionID && input.ProductVersionID > 0 {
		if err := EnsureUserCanReadProductVersion(ctx, doer, input.ProductVersionID); err != nil {
			return err
		}
	}
	item.Title = strings.TrimSpace(input.Title)
	item.Description = strings.TrimSpace(input.Description)
	item.DescriptionFormat = input.DescriptionFormat
	item.ExpectedResult = strings.TrimSpace(input.ExpectedResult)
	item.AcceptanceCriteria = strings.TrimSpace(input.AcceptanceCriteria)
	item.RequirementType = strings.TrimSpace(input.RequirementType)
	item.OwnerID, item.ProductVersionID = input.OwnerID, input.ProductVersionID
	sourceType := strings.TrimSpace(input.SourceType)
	if sourceType == "" {
		sourceType = item.SourceType
	}
	if sourceType == "" {
		sourceType = odm_model.RequirementSourceManual
	}
	if !odm_model.IsValidRequirementSource(sourceType) {
		return fmt.Errorf("需求来源不正确")
	}
	if item.SourceMailMessageID > 0 && sourceType != odm_model.RequirementSourceMail {
		// Keep the original mail trace even if the displayed source is later adjusted.
	}
	item.SourceType = sourceType

	item.BrandID = input.BrandID
	item.BrandPositionNote = strings.TrimSpace(input.BrandPositionNote)
	item.ProductCategory = strings.TrimSpace(input.ProductCategory)
	item.ProductForm = strings.TrimSpace(input.ProductForm)
	item.CapacitySpec = strings.TrimSpace(input.CapacitySpec)
	item.Texture = strings.TrimSpace(input.Texture)
	item.Color = strings.TrimSpace(input.Color)
	item.Efficacy = strings.TrimSpace(input.Efficacy)
	item.IngredientPreference = strings.TrimSpace(input.IngredientPreference)
	item.Packaging = strings.TrimSpace(input.Packaging)
	item.TargetMarket = strings.TrimSpace(input.TargetMarket)
	item.TargetConsumer = strings.TrimSpace(input.TargetConsumer)
	item.SalesChannel = strings.TrimSpace(input.SalesChannel)
	item.CompetitorBenchmark = strings.TrimSpace(input.CompetitorBenchmark)
	item.UsageScenario = strings.TrimSpace(input.UsageScenario)
	item.LaunchMilestone = strings.TrimSpace(input.LaunchMilestone)
	item.MarketingSupport = strings.TrimSpace(input.MarketingSupport)
	item.WhyChangeSupplier = strings.TrimSpace(input.WhyChangeSupplier)
	item.DecisionFocus = strings.TrimSpace(input.DecisionFocus)
	item.BusinessChallenge = strings.TrimSpace(input.BusinessChallenge)
	item.WhyChooseUs = strings.TrimSpace(input.WhyChooseUs)
	item.DecisionProcess = strings.TrimSpace(input.DecisionProcess)

	_, err = db.GetEngine(ctx).ID(id).Cols(
		"title", "description", "description_format", "expected_result", "acceptance_criteria",
		"requirement_type", "owner_id", "product_version_id", "source_type",
		"brand_id", "brand_position_note", "product_category", "product_form", "capacity_spec",
		"texture", "color", "efficacy", "ingredient_preference", "packaging",
		"target_market", "target_consumer", "sales_channel", "competitor_benchmark",
		"usage_scenario", "launch_milestone", "marketing_support",
		"why_change_supplier", "decision_focus", "business_challenge", "why_choose_us", "decision_process",
	).Update(item)
	return err
}

func validateRequirementInput(ctx context.Context, input RequirementInput, previousOwner, previousVersion int64) error {
	if strings.TrimSpace(input.Title) == "" {
		return fmt.Errorf("需求标题不能为空")
	}
	if utf8.RuneCountInString(strings.TrimSpace(input.Title)) > 255 || utf8.RuneCountInString(input.RequirementType) > 100 {
		return fmt.Errorf("需求标题或类型超出允许长度")
	}
	if input.OwnerID <= 0 {
		return fmt.Errorf("需求负责人不正确")
	}
	owner, err := user_model.GetUserByID(ctx, input.OwnerID)
	if err != nil || owner.IsOrganization() || ((!owner.IsActive || owner.ProhibitLogin) && input.OwnerID != previousOwner) {
		return fmt.Errorf("需求负责人不是有效的系统用户")
	}
	if input.ProjectID < 0 || input.ProductVersionID < 0 {
		return fmt.Errorf("产品版本无效")
	}
	if input.ProductVersionID > 0 && input.ProductVersionID != previousVersion {
		if _, err := odm_model.GetProductVersionByID(ctx, input.ProductVersionID); err != nil {
			return fmt.Errorf("产品版本无效")
		}
	}
	if err := validateRequirementCommercialFields(ctx, input); err != nil {
		return err
	}
	return nil
}

// ValidateProjectType preserves a disabled historical selection, without making
// a type mandatory for existing projects or inventing a default classification.
func ValidateProjectType(ctx context.Context, id, previous int64) error {
	if id == 0 {
		return nil
	}
	if id < 0 {
		return fmt.Errorf("机会点类型无效")
	}
	item, err := odm_model.GetProjectTypeByID(ctx, id)
	if err != nil {
		return err
	}
	if item.Status != "enabled" && id != previous {
		return fmt.Errorf("机会点类型已停用")
	}
	return nil
}

func SaveProjectType(ctx context.Context, id int64, name, status string, sortOrder int) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return fmt.Errorf("机会点类型名称须为 1 至 100 字")
	}
	if status != "enabled" && status != "disabled" {
		return fmt.Errorf("机会点类型状态不正确")
	}
	if id > 0 {
		if _, err := odm_model.GetProjectTypeByID(ctx, id); err != nil {
			return err
		}
	}
	exists, err := db.GetEngine(ctx).Where("name = ? AND id <> ?", name, id).Exist(new(odm_model.ProjectType))
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("机会点类型名称已存在")
	}
	item := &odm_model.ProjectType{ID: id, Name: name, Status: status, SortOrder: sortOrder}
	if id <= 0 {
		_, err = db.GetEngine(ctx).Insert(item)
	} else {
		_, err = db.GetEngine(ctx).ID(id).Cols("name", "status", "sort_order").Update(item)
	}
	return err
}

// UpdateProjectMainInfo only changes the existing project's business fields.
// Owner/team-leader synchronization follows project creation; lifecycle and source relationships remain separate.
func UpdateProjectMainInfo(ctx context.Context, doer *user_model.User, id int64, input CreateProjectInput) error {
	if err := EnsureBusinessWritable(ctx, "project", id); err != nil {
		return err
	}
	if err := EnsureCanReadProject(ctx, doer, id); err != nil {
		return err
	}
	project, err := odm_model.GetProjectByID(ctx, id)
	if err != nil {
		return err
	}
	if strings.TrimSpace(input.ProjectName) == "" || utf8.RuneCountInString(input.ProjectName) > 255 {
		return fmt.Errorf("机会点名称须为 1 至 255 字")
	}
	if input.TargetQuantity < 0 {
		return fmt.Errorf("销售数量目标不能为负数")
	}
	if !isValidProjectStatus(input.ProjectStatus) {
		return fmt.Errorf("机会点状态无效")
	}
	if err := ValidateProjectType(ctx, input.ProjectTypeID, project.ProjectTypeID); err != nil {
		return err
	}
	amount, err := ParseYuanToFen(input.TargetAmount)
	if err != nil {
		return err
	}
	start, err := ParseDate(input.PlanStartDate)
	if err != nil {
		return err
	}
	end, err := ParseDate(input.PlanEndDate)
	if err != nil {
		return err
	}
	if !start.IsZero() && !end.IsZero() && end.Before(start) {
		return fmt.Errorf("计划结束日期不能早于开始日期")
	}
	ownerID, err := ResolveBusinessOwner(ctx, input.OwnerName, project.OwnerID, project.OwnerID)
	if err != nil {
		return err
	}
	// The edit form does not move an opportunity between customers. A different
	// customer in the payload is rejected instead of silently mixed with the
	// brand, so the brand is always validated against the stored customer.
	if input.CustomerID > 0 && input.CustomerID != project.CustomerID {
		return fmt.Errorf("编辑机会点时不能更换客户")
	}
	if input.BrandID <= 0 {
		return fmt.Errorf("请选择品牌")
	}
	brand, err := ResolveProjectBrand(ctx, project.CustomerID, input.BrandID, project.BrandID)
	if err != nil {
		return err
	}
	annualFen, err := ParseYuanToFen(input.AnnualPurchaseAmount)
	if err != nil {
		return fmt.Errorf("预估年度采购额格式不正确")
	}
	marginBp, err := ParsePercentToBp(input.ExpectedGrossMargin)
	if err != nil {
		return err
	}
	kickoffAt, err := ParseDate(input.KickoffDate)
	if err != nil {
		return fmt.Errorf("立项日期格式不正确")
	}
	targetLaunchAt, err := ParseDate(input.TargetLaunchDate)
	if err != nil {
		return fmt.Errorf("目标上市时间格式不正确")
	}

	project.OwnerID = ownerID
	project.BrandID = 0
	if brand != nil {
		project.BrandID = brand.ID
	}
	project.ProjectName = strings.TrimSpace(input.ProjectName)
	project.Description = strings.TrimSpace(input.Description)
	project.ProjectTypeID, project.ProjectStatus = input.ProjectTypeID, input.ProjectStatus
	// Cooperation-level amount lives on AnnualPurchaseAmountFen. The older
	// opportunity target quantity/amount columns are no longer maintained here
	// so existing values are preserved.
	_ = amount
	project.PlanStartAt, project.PlanEndAt = start, end
	project.OpportunityType = strings.TrimSpace(input.OpportunityType)
	project.KickoffAt = kickoffAt
	project.CustomerPainPoints = strings.TrimSpace(input.CustomerPainPoints)
	project.AnnualPurchaseAmountFen = annualFen
	project.ExpectedGrossMarginBp = marginBp
	project.TargetLaunchAt = targetLaunchAt
	project.CooperationBackground = strings.TrimSpace(input.CooperationBackground)
	project.CloseReason = strings.TrimSpace(input.CloseReason)
	return db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := db.GetEngine(ctx).ID(id).Cols(
			"project_name", "owner_id", "description", "project_type_id", "project_status",
			"plan_start_at", "plan_end_at", "brand_id",
			"opportunity_type", "kickoff_at", "customer_pain_points",
			"annual_purchase_amount_fen", "expected_gross_margin_bp", "target_launch_at",
			"cooperation_background", "close_reason",
		).Update(project); err != nil {
			return err
		}
		team := new(odm_model.ProjectTeam)
		has, err := db.GetEngine(ctx).Where("project_id = ?", id).Get(team)
		if err != nil {
			return err
		}
		if !has {
			return fmt.Errorf("机会点团队不存在，无法同步负责人")
		}
		memberExists, err := db.GetEngine(ctx).Where("project_team_id = ? AND user_id = ?", team.ID, ownerID).Exist(new(odm_model.ProjectTeamMember))
		if err != nil {
			return err
		}
		if !memberExists {
			if _, err := db.GetEngine(ctx).Insert(&odm_model.ProjectTeamMember{ProjectTeamID: team.ID, UserID: ownerID, TeamRole: "leader", JoinedAt: time.Now()}); err != nil {
				return err
			}
		}
		_, err = db.GetEngine(ctx).ID(team.ID).Cols("team_leader_id").Update(&odm_model.ProjectTeam{TeamLeaderID: ownerID})
		return err
	})
}
