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

// RequirementStatus is independent from review and customer-confirmation states.
const (
	RequirementStatusOpen   = "open"
	RequirementStatusActive = "in_progress"
	RequirementStatusClosed = "closed"

	RequirementSourceManual     = "manual"
	RequirementSourceMail       = "mail"
	RequirementSourcePhone      = "phone"
	RequirementSourceVisit      = "visit"
	RequirementSourceExhibition = "exhibition"
	RequirementSourceOther      = "other"
)

type ProjectRequirement struct {
	ID                    int64     `xorm:"pk autoincr"`
	RequirementCode       string    `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	CustomerID            int64     `xorm:"NOT NULL INDEX"`
	ProjectID             int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProductVersionID      int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Title                 string    `xorm:"VARCHAR(255) NOT NULL"`
	Description           string    `xorm:"TEXT"`
	DescriptionFormat     string    `xorm:"VARCHAR(16) NOT NULL DEFAULT 'plain'"`
	ExpectedResult        string    `xorm:"TEXT"`
	AcceptanceCriteria    string    `xorm:"TEXT"`
	RequirementType       string    `xorm:"VARCHAR(100) INDEX"`
	BrandID               int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	BrandPositionNote     string    `xorm:"TEXT"`
	ProductCategory       string    `xorm:"VARCHAR(50) NOT NULL DEFAULT '' INDEX"`
	ProductForm           string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	CapacitySpec          string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Texture               string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Color                 string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Efficacy              string    `xorm:"TEXT"`
	IngredientPreference  string    `xorm:"TEXT"`
	Packaging             string    `xorm:"TEXT"`
	TargetMarket          string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	TargetConsumer        string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	SalesChannel          string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	CompetitorBenchmark   string    `xorm:"TEXT"`
	UsageScenario         string    `xorm:"TEXT"`
	LaunchMilestone       string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	MarketingSupport      string    `xorm:"TEXT"`
	WhyChangeSupplier     string    `xorm:"TEXT"`
	DecisionFocus         string    `xorm:"TEXT"`
	BusinessChallenge     string    `xorm:"TEXT"`
	WhyChooseUs           string    `xorm:"TEXT"`
	DecisionProcess       string    `xorm:"TEXT"`
	OwnerID               int64     `xorm:"NOT NULL INDEX"`
	Status                string    `xorm:"VARCHAR(30) NOT NULL INDEX"`
	InternalReviewStatus  string    `xorm:"VARCHAR(30) NOT NULL DEFAULT 'not_started'"`
	CustomerConfirmStatus string    `xorm:"VARCHAR(30) NOT NULL DEFAULT 'unconfirmed'"`
	SourceType            string    `xorm:"VARCHAR(30) NOT NULL DEFAULT 'manual' INDEX"`
	SourceMailMessageID   int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SourceNote            string    `xorm:"VARCHAR(500)"`
	IsApproved            bool      `xorm:"NOT NULL DEFAULT true"`
	CreatedBy             int64     `xorm:"NOT NULL INDEX"`
	CreatedAt             time.Time `xorm:"created"`
	UpdatedAt             time.Time `xorm:"updated"`
}

func (ProjectRequirement) TableName() string { return "odm_project_requirement" }

type RequirementFollowup struct {
	ID                  int64     `xorm:"pk autoincr"`
	RequirementID       int64     `xorm:"NOT NULL INDEX"`
	ContactedAt         time.Time `xorm:"DATETIME"`
	ContactPerson       string    `xorm:"VARCHAR(255)"`
	Content             string    `xorm:"TEXT NOT NULL"`
	NextStep            string    `xorm:"TEXT"`
	FollowupTypeID      int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	FollowupTypeName    string    `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	StatusBefore        string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	StatusAfter         string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	SourceMailMessageID int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CreatedBy           int64     `xorm:"NOT NULL INDEX"`
	CreatedByName       string    `xorm:"-"`
	CreatedAt           time.Time `xorm:"created"`
}

func (RequirementFollowup) TableName() string { return "odm_requirement_followup" }

type RequirementConfirmation struct {
	ID               int64     `xorm:"pk autoincr"`
	RequirementID    int64     `xorm:"NOT NULL INDEX"`
	ConfirmationType string    `xorm:"VARCHAR(30) NOT NULL INDEX"`
	Conclusion       string    `xorm:"VARCHAR(30) NOT NULL"`
	Snapshot         string    `xorm:"TEXT"`
	Evidence         string    `xorm:"TEXT"`
	Remark           string    `xorm:"TEXT"`
	ConfirmedBy      int64     `xorm:"NOT NULL INDEX"`
	ConfirmedAt      time.Time `xorm:"DATETIME"`
	CreatedAt        time.Time `xorm:"created"`
}

func (RequirementConfirmation) TableName() string { return "odm_requirement_confirmation" }

func init() {
	db.RegisterModel(new(ProjectRequirement))
	db.RegisterModel(new(RequirementFollowup))
	db.RegisterModel(new(RequirementConfirmation))
}

type RequirementListOptions struct {
	Keyword    string
	Status     string
	CustomerID int64
	ProjectID  int64
	OwnerID    int64
	UserID     int64
	// Scope is the unified data permission condition built by
	// services/odm.DataScopeCond. When it is set, UserID no longer restricts
	// the query.
	Scope    builder.Cond
	Page     int
	PageSize int
}

func ListProjectRequirements(ctx context.Context, opts RequirementListOptions) ([]*ProjectRequirement, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}
	countQuery := db.GetEngine(ctx).Table("odm_project_requirement")
	listQuery := db.GetEngine(ctx).Table("odm_project_requirement")
	if keyword := strings.TrimSpace(opts.Keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		condition := "(LOWER(requirement_code) LIKE ? OR LOWER(title) LIKE ? OR LOWER(description) LIKE ?)"
		countQuery = countQuery.Where(condition, like, like, like)
		listQuery = listQuery.Where(condition, like, like, like)
	}
	if opts.Status != "" {
		countQuery = countQuery.And("status = ?", opts.Status)
		listQuery = listQuery.And("status = ?", opts.Status)
	}
	if opts.CustomerID > 0 {
		countQuery = countQuery.And("customer_id = ?", opts.CustomerID)
		listQuery = listQuery.And("customer_id = ?", opts.CustomerID)
	}
	if opts.ProjectID > 0 {
		countQuery = countQuery.And("project_id = ?", opts.ProjectID)
		listQuery = listQuery.And("project_id = ?", opts.ProjectID)
	}
	if opts.OwnerID > 0 {
		countQuery = countQuery.And("owner_id = ?", opts.OwnerID)
		listQuery = listQuery.And("owner_id = ?", opts.OwnerID)
	}
	if opts.UserID > 0 {
		visibility := "((project_id = 0 AND (owner_id = ? OR created_by = ?)) OR project_id IN (SELECT pt.project_id FROM odm_project_team pt INNER JOIN odm_project_team_member pm ON pm.project_team_id = pt.id WHERE pm.user_id = ?))"
		countQuery = countQuery.And(visibility, opts.UserID, opts.UserID, opts.UserID)
		listQuery = listQuery.And(visibility, opts.UserID, opts.UserID, opts.UserID)
	}
	if opts.Scope != nil {
		countQuery = countQuery.Where(opts.Scope)
		listQuery = listQuery.Where(opts.Scope)
	}
	total, err := countQuery.Count(new(ProjectRequirement))
	if err != nil {
		return nil, 0, fmt.Errorf("统计需求失败: %w", err)
	}
	items := make([]*ProjectRequirement, 0)
	err = listQuery.Desc("updated_at").Desc("id").Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).Find(&items)
	if err != nil {
		return nil, 0, fmt.Errorf("查询需求失败: %w", err)
	}
	return items, total, nil
}

func GetProjectRequirementByID(ctx context.Context, id int64) (*ProjectRequirement, error) {
	if id <= 0 {
		return nil, fmt.Errorf("需求ID无效")
	}
	item := new(ProjectRequirement)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取需求失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("需求不存在")
	}
	return item, nil
}

func ListRequirementFollowups(ctx context.Context, requirementID int64) ([]*RequirementFollowup, error) {
	items := make([]*RequirementFollowup, 0)
	err := db.GetEngine(ctx).Where("requirement_id = ?", requirementID).Desc("contacted_at").Desc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询需求跟进失败: %w", err)
	}
	return items, nil
}

func ListRequirementConfirmations(ctx context.Context, requirementID int64) ([]*RequirementConfirmation, error) {
	items := make([]*RequirementConfirmation, 0)
	err := db.GetEngine(ctx).Where("requirement_id = ?", requirementID).Desc("confirmed_at").Desc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询需求确认记录失败: %w", err)
	}
	return items, nil
}

func IsValidRequirementSource(source string) bool {
	switch source {
	case RequirementSourceManual, RequirementSourceMail, RequirementSourcePhone, RequirementSourceVisit, RequirementSourceExhibition, RequirementSourceOther:
		return true
	default:
		return false
	}
}

func RequirementSourceLabel(source string) string {
	switch source {
	case RequirementSourceManual:
		return "手工登记"
	case RequirementSourceMail:
		return "邮件"
	case RequirementSourcePhone:
		return "电话"
	case RequirementSourceVisit:
		return "拜访"
	case RequirementSourceExhibition:
		return "展会"
	case RequirementSourceOther:
		return "其他"
	default:
		if source == "" {
			return "手工登记"
		}
		return source
	}
}
