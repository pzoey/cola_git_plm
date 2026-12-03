// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"

	"xorm.io/builder"
)

const (
	LeadStatusOpen       = "open"
	LeadStatusInProgress = "in_progress"
	LeadStatusWon        = "won"
	LeadStatusLost       = "lost"
	LeadStatusCancelled  = "cancelled"
)

func IsValidLeadStatus(status string) bool {
	switch status {
	case LeadStatusOpen, LeadStatusInProgress, LeadStatusWon, LeadStatusLost, LeadStatusCancelled:
		return true
	default:
		return false
	}
}

// IsLeadEffectiveStatus reports whether a lead in this status still counts as
// the effective follow-up record of its customer and product. Lost and
// cancelled leads do not block a new lead for the same product.
func IsLeadEffectiveStatus(status string) bool {
	switch status {
	case LeadStatusOpen, LeadStatusInProgress, LeadStatusWon:
		return true
	default:
		return false
	}
}

// LeadEffectiveStatuses lists the statuses counted by IsLeadEffectiveStatus.
var LeadEffectiveStatuses = []string{LeadStatusOpen, LeadStatusInProgress, LeadStatusWon}

// FindEffectiveLeadByCustomerProduct returns another effective lead of the
// same customer and product, or nil. excludeID skips the lead being saved.
func FindEffectiveLeadByCustomerProduct(ctx context.Context, customerID, productID, excludeID int64) (*Lead, error) {
	if customerID <= 0 || productID <= 0 {
		return nil, nil
	}
	item := new(Lead)
	has, err := db.GetEngine(ctx).Where("customer_id = ? AND product_id = ? AND id <> ?", customerID, productID, excludeID).
		In("status", LeadEffectiveStatuses).Asc("id").Get(item)
	if err != nil {
		return nil, fmt.Errorf("检查同一客户产品的有效线索失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

func LeadStatusLabel(status string) string {
	switch status {
	case LeadStatusOpen:
		return "待跟进"
	case LeadStatusInProgress:
		return "推进中"
	case LeadStatusWon:
		return "已成交"
	case LeadStatusLost:
		return "未成交"
	case LeadStatusCancelled:
		return "已取消"
	default:
		if status == "" {
			return "—"
		}
		return status
	}
}

// Lead.RequirementID is deprecated: it was the legacy single-requirement link.
// Since v419 requirement links live in odm_work_item_lead and the column is
// no longer written or read by the application.
type Lead struct {
	ID            int64  `xorm:"pk autoincr"`
	LeadCode      string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Name          string `xorm:"VARCHAR(255) NOT NULL"`
	CustomerID    int64  `xorm:"NOT NULL INDEX"`
	RequirementID int64  `xorm:"'work_item_id' NOT NULL DEFAULT 0 INDEX"`
	ProjectID     int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	// ProductVersionID is the legacy single configuration version of the
	// lead. It is no longer written by the lead form; it is kept for history
	// and for the published schema path requirement.lead.product_version.
	ProductVersionID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	// ProductID is the one product (Git repository) the lead follows
	// (PRD/SDD §24.7, v427). 0 means no repository yet (a brand-new product).
	// Once set it cannot be changed or cleared; another product needs a new lead.
	ProductID            int64      `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SalesExpectation     string     `xorm:"TEXT"`
	TargetQuantity       int        `xorm:"NOT NULL DEFAULT 0"`
	ProductCategory      string     `xorm:"VARCHAR(50) NOT NULL DEFAULT '' INDEX"`
	FirstOrderQuantity   int        `xorm:"NOT NULL DEFAULT 0"`
	AnnualQuantity       int        `xorm:"NOT NULL DEFAULT 0"`
	TargetRetailPriceFen int64      `xorm:"NOT NULL DEFAULT 0"`
	FactoryPriceFen      int64      `xorm:"NOT NULL DEFAULT 0"`
	PaymentTerms         string     `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	DeliveryRequirement  string     `xorm:"TEXT"`
	MOQRequirement       string     `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	CooperationMode      string     `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	ConversionRate       int        `xorm:"NOT NULL DEFAULT 0"`
	ExpectedAmountFen    int64      `xorm:"NOT NULL DEFAULT 0"`
	ExpectedCloseAt      *time.Time `xorm:"DATETIME"`
	OwnerID              int64      `xorm:"NOT NULL INDEX"`
	Status               string     `xorm:"VARCHAR(30) NOT NULL INDEX"`
	// BusinessStage is the code of the lead business stage (odm_lead_stage,
	// v440); empty when not set. It decides which requirement categories
	// the lead may start (T01/T03).
	BusinessStage string    `xorm:"VARCHAR(30) NOT NULL DEFAULT '' INDEX"`
	IsApproved    bool      `xorm:"NOT NULL DEFAULT true"`
	CreatedBy     int64     `xorm:"NOT NULL INDEX"`
	CreatedAt     time.Time `xorm:"created"`
	UpdatedAt     time.Time `xorm:"updated"`

	// Product brief fields moved from the requirement in v419 (PRD §24.1).
	// ProductCategory above is the reused synonym column.
	BrandID              int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	BrandPositionNote    string `xorm:"TEXT"`
	ProductForm          string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	CapacitySpec         string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Texture              string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Color                string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Efficacy             string `xorm:"TEXT"`
	IngredientPreference string `xorm:"TEXT"`
	Packaging            string `xorm:"TEXT"`
	TargetMarket         string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	TargetConsumer       string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	SalesChannel         string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	CompetitorBenchmark  string `xorm:"TEXT"`
	UsageScenario        string `xorm:"TEXT"`
	LaunchMilestone      string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	MarketingSupport     string `xorm:"TEXT"`
	WhyChangeSupplier    string `xorm:"TEXT"`
	DecisionFocus        string `xorm:"TEXT"`
	BusinessChallenge    string `xorm:"TEXT"`
	WhyChooseUs          string `xorm:"TEXT"`
	DecisionProcess      string `xorm:"TEXT"`
}

func (Lead) TableName() string { return "odm_lead" }

type LeadFollowup struct {
	ID                int64     `xorm:"pk autoincr"`
	LeadID            int64     `xorm:"NOT NULL INDEX"`
	Content           string    `xorm:"TEXT NOT NULL"`
	NextStep          string    `xorm:"TEXT"`
	ConversionRate    int       `xorm:"NOT NULL DEFAULT -1"`
	StatusBefore      string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	StatusAfter       string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	CreatedBy         int64     `xorm:"NOT NULL INDEX"`
	CreatedByName     string    `xorm:"-"`
	StatusBeforeLabel string    `xorm:"-"`
	StatusAfterLabel  string    `xorm:"-"`
	CreatedAt         time.Time `xorm:"created"`
}

func (LeadFollowup) TableName() string { return "odm_lead_followup" }

func init() {
	db.RegisterModel(new(Lead))
	db.RegisterModel(new(LeadFollowup))
}

type LeadListOptions struct {
	Keyword       string
	Status        string
	CustomerID    int64
	ProductID     int64
	RequirementID int64
	ProjectID     int64
	OwnerID       int64
	UserID        int64
	// Scope is the unified data permission condition built by
	// services/odm.DataScopeCond. When it is set, UserID no longer restricts
	// the query: the scope already contains the caller's identity.
	Scope    builder.Cond
	Page     int
	PageSize int
	// ListSpec is the column header filter and sort of the list page.
	ListSpec
}

func leadVisibilitySQL() string {
	return "(owner_id = ? OR created_by = ? OR (project_id > 0 AND project_id IN (SELECT pt.project_id FROM odm_project_team pt INNER JOIN odm_project_team_member pm ON pm.project_team_id = pt.id WHERE pm.user_id = ?)))"
}

func applyLeadListFilters(countQuery, listQuery db.Engine, opts LeadListOptions) (db.Engine, db.Engine) {
	if keyword := strings.TrimSpace(opts.Keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		condition := "(LOWER(lead_code) LIKE ? OR LOWER(name) LIKE ? OR LOWER(sales_expectation) LIKE ?)"
		countQuery = countQuery.Where(condition, like, like, like)
		listQuery = listQuery.Where(condition, like, like, like)
	}
	if opts.Status != "" {
		countQuery = countQuery.Where("status = ?", opts.Status)
		listQuery = listQuery.Where("status = ?", opts.Status)
	}
	if opts.CustomerID > 0 {
		countQuery = countQuery.Where("customer_id = ?", opts.CustomerID)
		listQuery = listQuery.Where("customer_id = ?", opts.CustomerID)
	}
	if opts.ProductID > 0 {
		countQuery = countQuery.Where("product_id = ?", opts.ProductID)
		listQuery = listQuery.Where("product_id = ?", opts.ProductID)
	}
	if opts.RequirementID > 0 {
		condition := "id IN (SELECT lead_id FROM odm_work_item_lead WHERE work_item_id = ?)"
		countQuery = countQuery.Where(condition, opts.RequirementID)
		listQuery = listQuery.Where(condition, opts.RequirementID)
	}
	if opts.ProjectID > 0 {
		countQuery = countQuery.Where("project_id = ?", opts.ProjectID)
		listQuery = listQuery.Where("project_id = ?", opts.ProjectID)
	}
	if opts.OwnerID > 0 {
		countQuery = countQuery.Where("owner_id = ?", opts.OwnerID)
		listQuery = listQuery.Where("owner_id = ?", opts.OwnerID)
	}
	if opts.UserID > 0 {
		visibility := leadVisibilitySQL()
		countQuery = countQuery.Where(visibility, opts.UserID, opts.UserID, opts.UserID)
		listQuery = listQuery.Where(visibility, opts.UserID, opts.UserID, opts.UserID)
	}
	if opts.Scope != nil {
		countQuery = countQuery.Where(opts.Scope)
		listQuery = listQuery.Where(opts.Scope)
	}
	return countQuery, listQuery
}

func ListLeads(ctx context.Context, opts LeadListOptions) ([]*Lead, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}
	countQuery, listQuery := applyLeadListFilters(
		db.GetEngine(ctx).Table("odm_lead"),
		db.GetEngine(ctx).Table("odm_lead"),
		opts,
	)
	total, err := opts.ListSpec.Where(countQuery).Count(new(Lead))
	if err != nil {
		return nil, 0, fmt.Errorf("统计线索失败: %w", err)
	}
	items := make([]*Lead, 0)
	err = opts.ListSpec.Order(opts.ListSpec.Where(listQuery), "updated_at", "id").Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).Find(&items)
	if err != nil {
		return nil, 0, fmt.Errorf("查询线索失败: %w", err)
	}
	return items, total, nil
}

func GetLeadByID(ctx context.Context, id int64) (*Lead, error) {
	if id <= 0 {
		return nil, fmt.Errorf("线索ID无效")
	}
	item := new(Lead)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取线索失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("线索不存在")
	}
	return item, nil
}

func CountLeadsByCustomer(ctx context.Context, customerID int64) (int64, error) {
	if customerID <= 0 {
		return 0, nil
	}
	return db.GetEngine(ctx).Where("customer_id = ?", customerID).Count(new(Lead))
}

func CountLeadsByRequirement(ctx context.Context, requirementID int64) (int64, error) {
	if requirementID <= 0 {
		return 0, nil
	}
	return db.GetEngine(ctx).Where("work_item_id = ?", requirementID).Count(new(RequirementLead))
}

func CountLeadsByProject(ctx context.Context, projectID int64) (int64, error) {
	if projectID <= 0 {
		return 0, nil
	}
	return db.GetEngine(ctx).Where("project_id = ?", projectID).Count(new(Lead))
}

func CountProjectTasksByLeadID(ctx context.Context, leadID int64) (int64, error) {
	if leadID <= 0 {
		return 0, nil
	}
	return db.GetEngine(ctx).Where("lead_id = ?", leadID).Count(new(ProjectTask))
}

func ListLeadFollowups(ctx context.Context, leadID int64, page, pageSize int) ([]*LeadFollowup, int64, error) {
	if leadID <= 0 {
		return nil, 0, fmt.Errorf("线索ID无效")
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	engine := db.GetEngine(ctx).Where("lead_id = ?", leadID)
	total, err := engine.Count(new(LeadFollowup))
	if err != nil {
		return nil, 0, fmt.Errorf("统计线索跟进记录失败: %w", err)
	}
	items := make([]*LeadFollowup, 0)
	err = db.GetEngine(ctx).Where("lead_id = ?", leadID).Desc("created_at").Desc("id").Limit(pageSize, (page-1)*pageSize).Find(&items)
	if err != nil {
		return nil, 0, fmt.Errorf("查询线索跟进记录失败: %w", err)
	}
	for _, item := range items {
		if item == nil {
			continue
		}
		item.StatusBeforeLabel = LeadStatusLabel(item.StatusBefore)
		item.StatusAfterLabel = LeadStatusLabel(item.StatusAfter)
	}
	return items, total, nil
}

// OpportunityRequirementCond selects the requirements of an opportunity: the
// requirements linked (odm_work_item_lead) to leads of the opportunity, and
// historical requirements owned directly by the opportunity (project_id),
// which stay traceable (PRD §24.7).
func OpportunityRequirementCond(projectID int64) builder.Cond {
	return builder.Or(
		builder.Eq{"project_id": projectID},
		builder.Expr("id IN (SELECT rl.work_item_id FROM odm_work_item_lead rl INNER JOIN odm_lead l ON l.id = rl.lead_id WHERE l.project_id = ?)", projectID),
	)
}

// ListRequirementsForOpportunity returns the requirements of an opportunity
// (see OpportunityRequirementCond), deduplicated by ID. A non-nil scope is
// the caller's requirement data scope.
func ListRequirementsForOpportunity(ctx context.Context, projectID int64, scope builder.Cond, page, pageSize int) ([]*ProjectRequirement, int64, error) {
	if projectID <= 0 {
		return nil, 0, fmt.Errorf("机会点ID无效")
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	cond := OpportunityRequirementCond(projectID)
	if scope != nil {
		cond = cond.And(scope)
	}
	total, err := db.GetEngine(ctx).Table("odm_work_item").Where(cond).Count(new(ProjectRequirement))
	if err != nil {
		return nil, 0, fmt.Errorf("统计机会点需求失败: %w", err)
	}
	items := make([]*ProjectRequirement, 0)
	err = db.GetEngine(ctx).Table("odm_work_item").Where(cond).
		Desc("updated_at").Desc("id").Limit(pageSize, (page-1)*pageSize).Find(&items)
	if err != nil {
		return nil, 0, fmt.Errorf("查询机会点需求失败: %w", err)
	}
	return items, total, nil
}

func FindCustomersByContactEmail(ctx context.Context, email string) ([]*Customer, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	items := make([]*Customer, 0)
	if email == "" {
		return items, nil
	}
	err := db.GetEngine(ctx).Where("id IN (SELECT customer_id FROM odm_customer_contact WHERE email = ?)", email).Asc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("按联系邮箱查找客户失败: %w", err)
	}
	return items, nil
}

// LeadProjectTotal is the rolled-up commercial amount of leads under one opportunity.
type LeadProjectTotal struct {
	ProjectID   int64
	LeadCount   int64
	AmountFen   int64
	WeightedFen int64
}

// SumLeadsByProjectIDs aggregates expected amount and weighted sales target
// (expected amount × conversion rate / 100) for each opportunity.
func SumLeadsByProjectIDs(ctx context.Context, projectIDs []int64) (map[int64]LeadProjectTotal, error) {
	result := make(map[int64]LeadProjectTotal, len(projectIDs))
	if len(projectIDs) == 0 {
		return result, nil
	}
	var leads []Lead
	if err := db.GetEngine(ctx).In("project_id", projectIDs).Where("project_id > ?", 0).Find(&leads); err != nil {
		return nil, err
	}
	for _, lead := range leads {
		item := result[lead.ProjectID]
		item.ProjectID = lead.ProjectID
		item.LeadCount++
		item.AmountFen += lead.ExpectedAmountFen
		if lead.ConversionRate > 0 && lead.ExpectedAmountFen > 0 {
			item.WeightedFen += lead.ExpectedAmountFen * int64(lead.ConversionRate) / 100
		}
		result[lead.ProjectID] = item
	}
	return result, nil
}
