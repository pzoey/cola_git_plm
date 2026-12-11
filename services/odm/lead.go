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
	mail_model "gitea.dev/models/mail"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

type LeadInput struct {
	Name       string
	CustomerID int64
	ProjectID  int64
	// ProductID is ignored on create; the warehouse is bound later. On update
	// it remains the one product the lead follows, and once set it cannot be
	// changed or cleared (PRD §24.1, §24.7).
	ProductID int64
	// ProductVersionID is a legacy input kept for source compatibility.
	// Neither creation nor editing uses it to bind the lead.
	ProductVersionID    int64
	SalesExpectation    string
	TargetQuantity      int
	ProductCategory     string
	FirstOrderQuantity  int
	AnnualQuantity      int
	TargetRetailPrice   string
	FactoryPrice        string
	PaymentTerms        string
	DeliveryRequirement string
	MOQRequirement      string
	CooperationMode     string
	// BusinessStage is the lead business stage code (v440): empty or an
	// enabled stage.
	BusinessStage   string
	Status          string // Edit only. Follow-ups never update this field.
	ConversionRate  int
	ExpectedAmount  string
	ExpectedCloseAt string
	OwnerID         int64
	CreatedBy       int64
	// SubmitToken is the rendered form token; it makes a double submit a single
	// approval instance.
	SubmitToken string

	LeadBriefInput
}

// LeadBriefInput carries the product brief fields that moved from the
// requirement to the lead in v419. ProductCategory stays on LeadInput because
// the lead already had that column.
type LeadBriefInput struct {
	BrandID              int64
	BrandPositionNote    string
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
}

// normalize trims the brief and checks the VARCHAR(255) columns; the other
// brief columns are TEXT.
func (b *LeadBriefInput) normalize() error {
	for _, field := range []*string{
		&b.BrandPositionNote, &b.ProductForm, &b.CapacitySpec, &b.Texture, &b.Color,
		&b.Efficacy, &b.IngredientPreference, &b.Packaging, &b.TargetMarket,
		&b.TargetConsumer, &b.SalesChannel, &b.CompetitorBenchmark, &b.UsageScenario,
		&b.LaunchMilestone, &b.MarketingSupport, &b.WhyChangeSupplier, &b.DecisionFocus,
		&b.BusinessChallenge, &b.WhyChooseUs, &b.DecisionProcess,
	} {
		*field = strings.TrimSpace(*field)
	}
	for _, field := range []string{
		b.ProductForm, b.CapacitySpec, b.Texture, b.Color,
		b.TargetMarket, b.TargetConsumer, b.SalesChannel, b.LaunchMilestone,
	} {
		if utf8.RuneCountInString(field) > 255 {
			return fmt.Errorf("产品形态、容量规格、质地、颜色、目标市场、目标人群、销售渠道、上市节点均不能超过 255 字")
		}
	}
	if b.BrandID < 0 {
		return fmt.Errorf("品牌参数不正确")
	}
	return nil
}

// applyTo copies the normalized brief onto the lead row.
func (b *LeadBriefInput) applyTo(lead *odm_model.Lead) {
	lead.BrandID = b.BrandID
	lead.BrandPositionNote = b.BrandPositionNote
	lead.ProductForm = b.ProductForm
	lead.CapacitySpec = b.CapacitySpec
	lead.Texture = b.Texture
	lead.Color = b.Color
	lead.Efficacy = b.Efficacy
	lead.IngredientPreference = b.IngredientPreference
	lead.Packaging = b.Packaging
	lead.TargetMarket = b.TargetMarket
	lead.TargetConsumer = b.TargetConsumer
	lead.SalesChannel = b.SalesChannel
	lead.CompetitorBenchmark = b.CompetitorBenchmark
	lead.UsageScenario = b.UsageScenario
	lead.LaunchMilestone = b.LaunchMilestone
	lead.MarketingSupport = b.MarketingSupport
	lead.WhyChangeSupplier = b.WhyChangeSupplier
	lead.DecisionFocus = b.DecisionFocus
	lead.BusinessChallenge = b.BusinessChallenge
	lead.WhyChooseUs = b.WhyChooseUs
	lead.DecisionProcess = b.DecisionProcess
}

// LeadBriefFromLead reads the brief of a stored lead, used to prefill the edit form.
func LeadBriefFromLead(lead *odm_model.Lead) LeadBriefInput {
	if lead == nil {
		return LeadBriefInput{}
	}
	return LeadBriefInput{
		BrandID: lead.BrandID, BrandPositionNote: lead.BrandPositionNote,
		ProductForm: lead.ProductForm, CapacitySpec: lead.CapacitySpec,
		Texture: lead.Texture, Color: lead.Color, Efficacy: lead.Efficacy,
		IngredientPreference: lead.IngredientPreference, Packaging: lead.Packaging,
		TargetMarket: lead.TargetMarket, TargetConsumer: lead.TargetConsumer,
		SalesChannel: lead.SalesChannel, CompetitorBenchmark: lead.CompetitorBenchmark,
		UsageScenario: lead.UsageScenario, LaunchMilestone: lead.LaunchMilestone,
		MarketingSupport: lead.MarketingSupport, WhyChangeSupplier: lead.WhyChangeSupplier,
		DecisionFocus: lead.DecisionFocus, BusinessChallenge: lead.BusinessChallenge,
		WhyChooseUs: lead.WhyChooseUs, DecisionProcess: lead.DecisionProcess,
	}
}

// leadBriefColumns are the brief columns written by UpdateLead.
var leadBriefColumns = []string{
	"brand_id", "brand_position_note", "product_form", "capacity_spec", "texture", "color",
	"efficacy", "ingredient_preference", "packaging", "target_market", "target_consumer",
	"sales_channel", "competitor_benchmark", "usage_scenario", "launch_milestone",
	"marketing_support", "why_change_supplier", "decision_focus", "business_challenge",
	"why_choose_us", "decision_process",
}

type LeadView struct {
	*odm_model.Lead
	StatusLabel      string
	OwnerName        string
	CustomerName     string
	CustomerCode     string
	RequirementCount int
	ProjectName      string
	ProjectCode      string
	// ProductName / ProductCode describe the bound product repository
	// (Lead.ProductID); ProductReadable is false when the doer may not see it.
	ProductName     string
	ProductCode     string
	ProductReadable bool
	// VersionCode / VersionName describe the legacy product_version_id,
	// kept read-only for history.
	VersionCode           string
	VersionName           string
	ExpectedAmountText    string
	ExpectedCloseAtText   string
	TargetRetailPriceText string
	FactoryPriceText      string
	WeightedAmountText    string
	BrandName             string
	// Requirements are the requirements linked through odm_work_item_lead.
	Requirements []*odm_model.ProjectRequirement
}

// CanReadLead delegates to the unified data scope of the lead object, so the
// configured visibility (management / team / department / all) always wins over
// the legacy owner-and-project shortcut.
func CanReadLead(ctx context.Context, doer *user_model.User, lead *odm_model.Lead) (bool, error) {
	if doer == nil || lead == nil {
		return false, nil
	}
	return CanReadData(ctx, doer, "lead", lead.ID)
}

func EnsureCanReadLead(ctx context.Context, doer *user_model.User, lead *odm_model.Lead) error {
	allowed, err := CanReadLead(ctx, doer, lead)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrDataScopeDenied
	}
	return nil
}

func GetReadableLead(ctx context.Context, doer *user_model.User, id int64) (*odm_model.Lead, error) {
	lead, err := odm_model.GetLeadByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := EnsureCanReadLead(ctx, doer, lead); err != nil {
		return nil, err
	}
	return lead, nil
}

// validateLeadAssociations checks the opportunity, brand, optional initial
// requirement and product repository. A lead always belongs to an opportunity:
// the independent lead mode is not offered.
func validateLeadAssociations(ctx context.Context, input *LeadInput) error {
	if input.ProjectID <= 0 {
		return fmt.Errorf("请选择所属机会点")
	}
	project, err := odm_model.GetProjectByID(ctx, input.ProjectID)
	if err != nil {
		return fmt.Errorf("所属机会点无效：%w", err)
	}
	if input.CustomerID <= 0 && project.CustomerID > 0 {
		input.CustomerID = project.CustomerID
	}
	if input.CustomerID <= 0 {
		return fmt.Errorf("请选择客户")
	}
	if _, err := odm_model.GetCustomerByID(ctx, input.CustomerID); err != nil {
		return fmt.Errorf("客户无效：%w", err)
	}
	if project.CustomerID > 0 && project.CustomerID != input.CustomerID {
		return fmt.Errorf("所属机会点必须属于同一客户")
	}
	if input.BrandID > 0 {
		brand, err := odm_model.GetBrandByID(ctx, input.BrandID)
		if err != nil {
			return fmt.Errorf("品牌不存在")
		}
		if brand.CustomerID != input.CustomerID {
			return fmt.Errorf("所选品牌不属于该机会点的客户")
		}
	}
	if input.ProductID > 0 {
		if _, err := odm_model.GetProductByID(ctx, input.ProductID); err != nil {
			return fmt.Errorf("产品仓库无效：%w", err)
		}
	}
	return nil
}

// ensureLeadProductUnique checks that the customer has no other effective
// lead for the same product (PRD §24.7). Existing duplicates are kept and
// listed for confirmation; they only block new bindings.
func ensureLeadProductUnique(ctx context.Context, customerID, productID, excludeID int64) error {
	if productID <= 0 {
		return nil
	}
	other, err := odm_model.FindEffectiveLeadByCustomerProduct(ctx, customerID, productID, excludeID)
	if err != nil {
		return err
	}
	if other != nil {
		return fmt.Errorf("该客户已有跟进同一产品的有效线索 %s（%s），同一客户和产品只能有一条有效线索", other.LeadCode, other.Name)
	}
	return nil
}

func normalizeLeadInput(input *LeadInput) (int64, *time.Time, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.SalesExpectation = strings.TrimSpace(input.SalesExpectation)
	if input.Name == "" {
		return 0, nil, fmt.Errorf("线索名称不能为空")
	}
	if utf8.RuneCountInString(input.Name) > 255 {
		return 0, nil, fmt.Errorf("线索名称须为 1 至 255 字")
	}
	input.ProductCategory = strings.TrimSpace(input.ProductCategory)
	input.PaymentTerms = strings.TrimSpace(input.PaymentTerms)
	input.DeliveryRequirement = strings.TrimSpace(input.DeliveryRequirement)
	input.MOQRequirement = strings.TrimSpace(input.MOQRequirement)
	input.CooperationMode = strings.TrimSpace(input.CooperationMode)
	if input.AnnualQuantity == 0 && input.TargetQuantity > 0 {
		input.AnnualQuantity = input.TargetQuantity
	}
	input.TargetQuantity = input.AnnualQuantity
	if input.FirstOrderQuantity < 0 || input.AnnualQuantity < 0 || input.TargetQuantity < 0 {
		return 0, nil, fmt.Errorf("订单数量不能为负数")
	}
	if !odm_model.IsValidProductCategory(input.ProductCategory) {
		return 0, nil, fmt.Errorf("产品品类不正确")
	}
	if !odm_model.IsValidCooperationMode(input.CooperationMode) {
		return 0, nil, fmt.Errorf("合作方式不正确")
	}
	if input.ConversionRate < 0 || input.ConversionRate > 100 {
		return 0, nil, fmt.Errorf("转化概率须在 0 至 100 之间")
	}
	if err := input.LeadBriefInput.normalize(); err != nil {
		return 0, nil, err
	}
	if input.OwnerID <= 0 || input.CreatedBy <= 0 {
		return 0, nil, fmt.Errorf("线索负责人不正确")
	}
	if input.ProjectID < 0 || input.ProductVersionID < 0 || input.ProductID < 0 {
		return 0, nil, fmt.Errorf("关联对象参数无效")
	}
	amountFen, err := ParseYuanToFen(input.ExpectedAmount)
	if err != nil {
		return 0, nil, err
	}
	var closeAt *time.Time
	if strings.TrimSpace(input.ExpectedCloseAt) != "" {
		parsed, err := ParseDate(input.ExpectedCloseAt)
		if err != nil {
			return 0, nil, fmt.Errorf("预计成交时间格式不正确")
		}
		closeAt = &parsed
	}
	return amountFen, closeAt, nil
}

// applyCreateLeadDefaults drops legacy create parameters and derives the
// customer and brand from the opportunity. Expected amount and close date are
// kept; other sales-forecast fields are cleared so old form posts and query
// parameters cannot write them.
func applyCreateLeadDefaults(ctx context.Context, input *LeadInput) error {
	if input == nil {
		return fmt.Errorf("线索参数无效")
	}
	if input.ProjectID <= 0 {
		return fmt.Errorf("请选择所属机会点")
	}
	project, err := odm_model.GetProjectByID(ctx, input.ProjectID)
	if err != nil {
		return fmt.Errorf("所属机会点无效：%w", err)
	}
	if project.CustomerID <= 0 {
		return fmt.Errorf("所属机会点尚未关联客户，无法登记线索")
	}
	input.CustomerID = project.CustomerID
	input.BrandID = project.BrandID
	input.ProductID = 0
	input.ProductVersionID = 0
	input.BusinessStage = ""
	input.SalesExpectation = ""
	input.TargetQuantity = 0
	input.FirstOrderQuantity = 0
	input.AnnualQuantity = 0
	input.TargetRetailPrice = ""
	input.FactoryPrice = ""
	input.PaymentTerms = ""
	input.DeliveryRequirement = ""
	input.MOQRequirement = ""
	input.CooperationMode = ""
	input.ConversionRate = 0
	input.BrandPositionNote = ""
	return nil
}

func CreateLead(ctx context.Context, doer *user_model.User, input LeadInput) (*odm_model.Lead, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("请先登录")
	}
	if input.CreatedBy <= 0 {
		input.CreatedBy = doer.ID
	}
	if err := applyCreateLeadDefaults(ctx, &input); err != nil {
		return nil, err
	}
	amountFen, closeAt, err := normalizeLeadInput(&input)
	if err != nil {
		return nil, err
	}
	if err := validateLeadAssociations(ctx, &input); err != nil {
		return nil, err
	}
	if input.BusinessStage, err = validateLeadBusinessStage(ctx, input.BusinessStage, ""); err != nil {
		return nil, err
	}
	retailFen, factoryFen, err := parseLeadPrices(&input)
	if err != nil {
		return nil, err
	}
	if err := EnsureCanReadProject(ctx, doer, input.ProjectID); err != nil {
		return nil, err
	}
	if input.ProductID > 0 {
		if err := EnsureUserCanReadProduct(ctx, doer, input.ProductID); err != nil {
			return nil, fmt.Errorf("无权选择该产品仓库")
		}
	}
	item := new(odm_model.Lead)
	result, err := CreateBusinessWithApproval(ctx, ApprovalCreateRequest{
		BusinessType: "lead",
		Title:        input.Name,
		Initiator:    doer,
		SubmitToken:  input.SubmitToken,
		Store: func(ctx context.Context, pending bool) (int64, string, error) {
			lead := &odm_model.Lead{
				LeadCode:             fmt.Sprintf("LEAD-%d", time.Now().UnixNano()),
				Name:                 input.Name,
				CustomerID:           input.CustomerID,
				ProjectID:            input.ProjectID,
				ProductID:            input.ProductID,
				SalesExpectation:     input.SalesExpectation,
				TargetQuantity:       input.TargetQuantity,
				ProductCategory:      input.ProductCategory,
				FirstOrderQuantity:   input.FirstOrderQuantity,
				AnnualQuantity:       input.AnnualQuantity,
				TargetRetailPriceFen: retailFen,
				FactoryPriceFen:      factoryFen,
				PaymentTerms:         input.PaymentTerms,
				DeliveryRequirement:  input.DeliveryRequirement,
				MOQRequirement:       input.MOQRequirement,
				CooperationMode:      input.CooperationMode,
				BusinessStage:        input.BusinessStage,
				ConversionRate:       input.ConversionRate,
				ExpectedAmountFen:    amountFen,
				ExpectedCloseAt:      closeAt,
				OwnerID:              input.OwnerID,
				Status:               odm_model.LeadStatusOpen,
				IsApproved:           !pending,
				CreatedBy:            input.CreatedBy,
			}
			input.LeadBriefInput.applyTo(lead)
			if err := ensureLeadProductProject(ctx, doer, lead.ProjectID, lead.ProductID); err != nil {
				return 0, "", err
			}
			if err := ensureLeadProductUnique(ctx, lead.CustomerID, lead.ProductID, 0); err != nil {
				return 0, "", err
			}
			if _, err := db.GetEngine(ctx).Insert(lead); err != nil {
				return 0, "", fmt.Errorf("创建线索失败：%w", err)
			}
			*item = *lead
			return lead.ID, lead.Name, nil
		},
	})
	if err != nil {
		return nil, err
	}
	if item.ID == 0 && result != nil && result.BusinessID > 0 {
		if loaded, loadErr := odm_model.GetLeadByID(ctx, result.BusinessID); loadErr == nil {
			item = loaded
		}
	}
	if item.IsApproved && item.ProductID > 0 {
		syncProductGitAccessAfterChange(ctx, item.ProductID)
	}
	return item, nil
}

func UpdateLead(ctx context.Context, doer *user_model.User, id int64, input LeadInput) error {
	previous, err := GetReadableLead(ctx, doer, id)
	if err != nil {
		return err
	}
	if err := ensureLeadReviewSettled(ctx, previous); err != nil {
		return err
	}
	err = db.WithTx(ctx, func(tx context.Context) error {
		// Serialize first binding and edits so two requests cannot each
		// bind the same previously unbound lead to a different repository.
		if _, err := db.GetEngine(tx).ID(id).SetExpr("id", "id").NoAutoTime().Update(new(odm_model.Lead)); err != nil {
			return err
		}
		return updateLead(tx, doer, id, input)
	})
	if err == nil && previous.IsApproved && previous.ProductID == 0 && input.ProductID > 0 {
		syncProductGitAccessAfterChange(ctx, input.ProductID)
	}
	return err
}

func updateLead(ctx context.Context, doer *user_model.User, id int64, input LeadInput) error {
	if err := EnsureBusinessWritable(ctx, "lead", id); err != nil {
		return err
	}
	lead, err := GetReadableLead(ctx, doer, id)
	if err != nil {
		return err
	}
	input.CreatedBy = lead.CreatedBy
	input.Status = strings.TrimSpace(input.Status)
	if input.Status == "" {
		input.Status = lead.Status
	} else if !odm_model.IsValidLeadStatus(input.Status) {
		return fmt.Errorf("线索状态不正确")
	}
	// The legacy product version is kept as stored; the form no longer edits it.
	input.ProductVersionID = 0
	// The product binding is fixed once set (PRD §24.1): an empty or equal
	// value keeps it, a different product is rejected.
	if lead.ProductID > 0 {
		if lead.ProjectID > 0 && input.ProjectID != lead.ProjectID {
			return fmt.Errorf("已绑定产品的线索不能移到其他机会点，请复制产品并新建线索")
		}
		if input.ProductID > 0 && input.ProductID != lead.ProductID {
			return fmt.Errorf("线索已绑定产品仓库，不能更换；跟进其他产品请新建线索")
		}
		input.ProductID = lead.ProductID
	}
	amountFen, closeAt, err := normalizeLeadInput(&input)
	if err != nil {
		return err
	}
	if err := validateLeadAssociations(ctx, &input); err != nil {
		return err
	}
	if input.BusinessStage, err = validateLeadBusinessStage(ctx, input.BusinessStage, lead.BusinessStage); err != nil {
		return err
	}
	if input.CustomerID != lead.CustomerID {
		linkedByMail, err := mail_model.LeadHasMailLinks(ctx, id)
		if err != nil {
			return err
		}
		if linkedByMail {
			return fmt.Errorf("线索已关联邮件，不能改到其他客户；请先解除邮件与线索的关联")
		}
		// Requirement links require the same customer on both sides.
		linkedIDs, err := odm_model.ListRequirementIDsByLead(ctx, id)
		if err != nil {
			return err
		}
		if len(linkedIDs) > 0 {
			return fmt.Errorf("线索已关联工作事项，不能改到其他客户的机会点；请先解除需求关联")
		}
	}
	retailFen, factoryFen, err := parseLeadPrices(&input)
	if err != nil {
		return err
	}
	if input.ProjectID != lead.ProjectID {
		if err := EnsureCanReadProject(ctx, doer, input.ProjectID); err != nil {
			return err
		}
	}
	if input.ProductID > 0 && input.ProductID != lead.ProductID {
		if err := EnsureUserCanReadProduct(ctx, doer, input.ProductID); err != nil {
			return fmt.Errorf("无权选择该产品仓库")
		}
	}
	if input.ProductID > 0 && (input.ProductID != lead.ProductID || input.ProjectID != lead.ProjectID || input.CustomerID != lead.CustomerID ||
		(!odm_model.IsLeadEffectiveStatus(lead.Status) && odm_model.IsLeadEffectiveStatus(input.Status))) {
		// Serialize new bindings and reactivation across leads for the same
		// customer; the existing uniqueness check ignores this lead.
		if _, err := odm_model.GetCustomerByIDForUpdate(ctx, input.CustomerID); err != nil {
			return err
		}
		if input.ProductID != lead.ProductID || input.ProjectID != lead.ProjectID {
			if err := ensureLeadProductProject(ctx, doer, input.ProjectID, input.ProductID); err != nil {
				return err
			}
		}
		if err := ensureLeadProductUnique(ctx, input.CustomerID, input.ProductID, lead.ID); err != nil {
			return err
		}
	}
	lead.Name = input.Name
	lead.CustomerID = input.CustomerID
	lead.ProjectID = input.ProjectID
	lead.ProductID = input.ProductID
	lead.Status = input.Status
	lead.SalesExpectation = input.SalesExpectation
	lead.TargetQuantity = input.TargetQuantity
	lead.ProductCategory = input.ProductCategory
	lead.FirstOrderQuantity = input.FirstOrderQuantity
	lead.AnnualQuantity = input.AnnualQuantity
	lead.TargetRetailPriceFen = retailFen
	lead.FactoryPriceFen = factoryFen
	lead.PaymentTerms = input.PaymentTerms
	lead.DeliveryRequirement = input.DeliveryRequirement
	lead.MOQRequirement = input.MOQRequirement
	lead.CooperationMode = input.CooperationMode
	lead.BusinessStage = input.BusinessStage
	lead.ConversionRate = input.ConversionRate
	lead.ExpectedAmountFen = amountFen
	lead.ExpectedCloseAt = closeAt
	lead.OwnerID = input.OwnerID
	input.LeadBriefInput.applyTo(lead)
	cols := []string{
		"name", "customer_id", "project_id", "product_id", "status",
		"sales_expectation", "target_quantity", "product_category", "first_order_quantity", "annual_quantity",
		"target_retail_price_fen", "factory_price_fen", "payment_terms", "delivery_requirement",
		"moq_requirement", "cooperation_mode", "business_stage", "conversion_rate",
		"expected_amount_fen", "expected_close_at", "owner_id",
	}
	_, err = db.GetEngine(ctx).ID(id).Cols(append(cols, leadBriefColumns...)...).Update(lead)
	if err != nil {
		return fmt.Errorf("更新线索失败：%w", err)
	}
	return nil
}

// CanAddLeadFollowup is the write policy for the shared notes of a lead.
// The lead owner can add notes even if not listed on the opportunity team.
// Broad read access alone does not grant permission to add notes.
func CanAddLeadFollowup(ctx context.Context, doer *user_model.User, lead *odm_model.Lead) (bool, error) {
	if doer == nil || doer.ID <= 0 || lead == nil {
		return false, nil
	}
	readable, err := CanReadLead(ctx, doer, lead)
	if err != nil || !readable {
		return false, err
	}
	if lead.OwnerID == doer.ID {
		return true, nil
	}
	if lead.ProjectID <= 0 {
		return false, nil
	}
	owner, err := db.GetEngine(ctx).ID(lead.ProjectID).Where("owner_id = ?", doer.ID).Exist(new(odm_model.Project))
	if err != nil || owner {
		return owner, err
	}
	return isProjectTeamMember(ctx, doer, lead.ProjectID)
}

// AppendLeadFollowup stores only the note, author and time.
func AppendLeadFollowup(ctx context.Context, doer *user_model.User, leadID int64, content string) error {
	content = strings.TrimSpace(content)
	if content == "" {
		return fmt.Errorf("请填写跟进内容")
	}
	lead, err := GetReadableLead(ctx, doer, leadID)
	if err != nil {
		return err
	}
	allowed, err := CanAddLeadFollowup(ctx, doer, lead)
	if err != nil {
		return err
	}
	if !allowed {
		return fmt.Errorf("只有线索负责人、所属机会点负责人及该团队成员可以添加跟进记录")
	}
	_, err = insertLeadFollowup(ctx, doer.ID, lead.ID, content)
	return err
}

func insertLeadFollowup(ctx context.Context, actorID, leadID int64, content string) (*odm_model.LeadFollowup, error) {
	record := &odm_model.LeadFollowup{LeadID: leadID, Content: content, CreatedBy: actorID, ConversionRate: -1}
	if _, err := db.GetEngine(ctx).Insert(record); err != nil {
		return nil, fmt.Errorf("保存线索跟进记录失败：%w", err)
	}
	return record, nil
}

func DeleteLead(ctx context.Context, doer *user_model.User, id int64) error {
	if err := EnsureBusinessWritable(ctx, "lead", id); err != nil {
		return err
	}
	var productID int64
	var leadMailObjects []string
	err := db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := db.GetEngine(ctx).ID(id).SetExpr("id", "id").NoAutoTime().Update(new(odm_model.Lead)); err != nil {
			return err
		}
		lead, err := GetReadableLead(ctx, doer, id)
		if err != nil {
			return err
		}
		if lead.OwnerID != doer.ID && lead.CreatedBy != doer.ID {
			return fmt.Errorf("仅负责人和创建人可以删除线索")
		}
		count, err := odm_model.CountProjectTasksByLeadID(ctx, id)
		if err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("该线索已关联工作任务，不能删除")
		}
		if _, err := db.GetEngine(ctx).Where("lead_id = ?", id).Delete(new(odm_model.LeadFollowup)); err != nil {
			return fmt.Errorf("删除线索进展失败：%w", err)
		}
		if err := odm_model.DeleteRequirementLeadsByLead(ctx, id); err != nil {
			return err
		}
		leadMailObjects, err = deleteLeadMailCaptures(ctx, id)
		if err != nil {
			return err
		}
		if err := mail_model.DeleteLeadLinks(ctx, id); err != nil {
			return err
		}
		affected, err := db.GetEngine(ctx).ID(id).Delete(new(odm_model.Lead))
		if err != nil {
			return fmt.Errorf("删除线索失败：%w", err)
		}
		if affected == 0 {
			return fmt.Errorf("线索不存在")
		}
		productID = lead.ProductID
		return nil
	})
	if err == nil {
		cleanLeadMailObjects(leadMailObjects)
		syncProductGitAccessAfterChange(ctx, productID)
	}
	return err
}

func decorateLead(ctx context.Context, doer *user_model.User, lead *odm_model.Lead) *LeadView {
	view := &LeadView{
		Lead:                  lead,
		StatusLabel:           odm_model.LeadStatusLabel(lead.Status),
		ExpectedAmountText:    FormatFen(lead.ExpectedAmountFen),
		TargetRetailPriceText: FormatFen(lead.TargetRetailPriceFen),
		FactoryPriceText:      FormatFen(lead.FactoryPriceFen),
		OwnerName:             resolveUserDisplayName(ctx, lead.OwnerID),
	}
	if lead.ExpectedAmountFen > 0 && lead.ConversionRate > 0 {
		view.WeightedAmountText = FormatFen(lead.ExpectedAmountFen * int64(lead.ConversionRate) / 100)
	} else {
		view.WeightedAmountText = FormatFen(0)
	}
	if lead.ExpectedCloseAt != nil && !lead.ExpectedCloseAt.IsZero() {
		view.ExpectedCloseAtText = lead.ExpectedCloseAt.Format("2006-01-02")
	}
	if customer, err := odm_model.GetCustomerByID(ctx, lead.CustomerID); err == nil {
		view.CustomerName = customer.CustomerName
		view.CustomerCode = customer.CustomerCode
	}
	if requirements, err := odm_model.ListRequirementsByLead(ctx, lead.ID); err == nil {
		view.Requirements = requirements
		view.RequirementCount = len(requirements)
	}
	if lead.BrandID > 0 {
		if brand, err := odm_model.GetBrandByID(ctx, lead.BrandID); err == nil {
			view.BrandName = brand.BrandName
		}
	}
	if lead.ProjectID > 0 {
		if project, err := odm_model.GetProjectByID(ctx, lead.ProjectID); err == nil {
			view.ProjectName = project.ProjectName
			view.ProjectCode = project.ProjectCode
		}
	}
	if lead.ProductID > 0 {
		allowed := true
		if doer != nil {
			ok, err := CanReadProductData(ctx, doer, lead.ProductID)
			allowed = err == nil && ok
		}
		if !allowed {
			view.ProductName = "暂无权限查看该产品仓库"
		} else if product, err := odm_model.GetProductByID(ctx, lead.ProductID); err == nil {
			view.ProductReadable = true
			view.ProductName = product.ProductName
			view.ProductCode = product.ProductCode
		} else {
			view.ProductName = "产品仓库不存在或已删除"
		}
	}
	if lead.ProductVersionID > 0 {
		allowed := true
		if doer != nil {
			ok, err := CanUserReadProductVersion(ctx, doer, lead.ProductVersionID)
			allowed = err == nil && ok
		}
		if allowed {
			if version, err := odm_model.GetProductVersionByID(ctx, lead.ProductVersionID); err == nil {
				view.VersionCode = version.VersionCode
				view.VersionName = version.VersionName
			}
		} else {
			view.VersionName = "暂无权限查看该产品版本"
		}
	}
	return view
}

func DecorateLeads(ctx context.Context, doer *user_model.User, items []*odm_model.Lead) []*LeadView {
	views := make([]*LeadView, 0, len(items))
	for _, item := range items {
		views = append(views, decorateLead(ctx, doer, item))
	}
	return views
}

func GetLeadView(ctx context.Context, doer *user_model.User, id int64) (*LeadView, error) {
	lead, err := GetReadableLead(ctx, doer, id)
	if err != nil {
		return nil, err
	}
	return decorateLead(ctx, doer, lead), nil
}

func parseLeadPrices(input *LeadInput) (retailFen, factoryFen int64, err error) {
	retailFen, err = ParseYuanToFen(input.TargetRetailPrice)
	if err != nil {
		return 0, 0, fmt.Errorf("目标零售价格式不正确")
	}
	factoryFen, err = ParseYuanToFen(input.FactoryPrice)
	if err != nil {
		return 0, 0, fmt.Errorf("出厂价格式不正确")
	}
	return retailFen, factoryFen, nil
}

// SyncOpportunityCategoryLeads creates a lead for each selected product category
// that does not already exist on the opportunity. Existing leads are left in place.
func SyncOpportunityCategoryLeads(ctx context.Context, doer *user_model.User, project *odm_model.Project, categories []string) error {
	if doer == nil || project == nil || project.ID <= 0 {
		return fmt.Errorf("机会点或当前用户无效")
	}
	categories = odm_model.NormalizeProductCategories(categories)
	if len(categories) == 0 {
		return nil
	}
	existing, _, err := odm_model.ListLeads(ctx, odm_model.LeadListOptions{ProjectID: project.ID, Page: 1, PageSize: 1000})
	if err != nil {
		return err
	}
	have := make(map[string]bool, len(existing))
	for _, lead := range existing {
		if lead.ProductCategory != "" {
			have[lead.ProductCategory] = true
		}
	}
	var firstErr error
	for _, category := range categories {
		if have[category] {
			continue
		}
		_, err := CreateLead(ctx, doer, LeadInput{
			Name:            project.ProjectName + " · " + category,
			CustomerID:      project.CustomerID,
			ProjectID:       project.ID,
			ProductCategory: category,
			OwnerID:         project.OwnerID,
			CreatedBy:       doer.ID,
		})
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("创建品类「%s」线索失败：%w", category, err)
		}
	}
	return firstErr
}
