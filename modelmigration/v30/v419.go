// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

// requirementLeadV419 is the many-to-many link between requirements and leads.
type requirementLeadV419 struct {
	ID            int64     `xorm:"pk autoincr"`
	RequirementID int64     `xorm:"NOT NULL INDEX UNIQUE(requirement_lead)"`
	LeadID        int64     `xorm:"NOT NULL INDEX UNIQUE(requirement_lead)"`
	CreatedBy     int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt     time.Time `xorm:"created"`
}

func (requirementLeadV419) TableName() string { return "odm_requirement_lead" }

// leadV419 is the full lead shape after the v417 product-brief fields move from
// the requirement to the lead. product_category already existed and is reused.
// requirement_id is kept but is no longer written by the application.
type leadV419 struct {
	ID                   int64      `xorm:"pk autoincr"`
	LeadCode             string     `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Name                 string     `xorm:"VARCHAR(255) NOT NULL"`
	CustomerID           int64      `xorm:"NOT NULL INDEX"`
	RequirementID        int64      `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProjectID            int64      `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProductVersionID     int64      `xorm:"NOT NULL DEFAULT 0 INDEX"`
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
	IsApproved           bool       `xorm:"NOT NULL DEFAULT true"`
	CreatedBy            int64      `xorm:"NOT NULL INDEX"`
	CreatedAt            time.Time  `xorm:"created"`
	UpdatedAt            time.Time  `xorm:"updated"`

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

func (leadV419) TableName() string { return "odm_lead" }

// requirementV419 is the requirement shape after the 22 product-brief columns
// are dropped. It is synced after the drop so SQLite gets back the indexes that
// the table rebuild inside DropTableColumns removes.
type requirementV419 struct {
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

func (requirementV419) TableName() string { return "odm_project_requirement" }

// requirementBriefColumnsV419 are the v417 columns removed from the requirement.
// Their values are not migrated to the lead (PRD §24.1).
var requirementBriefColumnsV419 = []string{
	"brand_id", "brand_position_note", "product_category", "product_form",
	"capacity_spec", "texture", "color", "efficacy", "ingredient_preference",
	"packaging", "target_market", "target_consumer", "sales_channel",
	"competitor_benchmark", "usage_scenario", "launch_milestone",
	"marketing_support", "why_change_supplier", "decision_focus",
	"business_challenge", "why_choose_us", "decision_process",
}

// MoveRequirementBriefToLead adds the requirement-lead link table, adds the
// product-brief columns to the lead, backfills links from the legacy single
// lead.requirement_id and drops the 22 brief columns from the requirement.
func MoveRequirementBriefToLead(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(requirementLeadV419),
		new(leadV419),
	); err != nil {
		return fmt.Errorf("同步需求线索关联表及线索字段失败: %w", err)
	}

	// Development stage: a plain backfill is enough. Links whose requirement no
	// longer exists are skipped; re-running does not create duplicates.
	if _, err := x.Exec(`INSERT INTO odm_requirement_lead (requirement_id, lead_id, created_by, created_at)
SELECT l.requirement_id, l.id, l.created_by, l.created_at FROM odm_lead l
WHERE l.requirement_id > 0
  AND EXISTS (SELECT 1 FROM odm_project_requirement r WHERE r.id = l.requirement_id)
  AND NOT EXISTS (SELECT 1 FROM odm_requirement_lead rl WHERE rl.requirement_id = l.requirement_id AND rl.lead_id = l.id)`); err != nil {
		return fmt.Errorf("回填需求线索关联失败: %w", err)
	}

	existing := make([]string, 0, len(requirementBriefColumnsV419))
	for _, column := range requirementBriefColumnsV419 {
		exists, err := x.Dialect().IsColumnExist(x.DB(), ctx, "odm_project_requirement", column)
		if err != nil {
			return fmt.Errorf("检查需求字段 %s 失败: %w", column, err)
		}
		if exists {
			existing = append(existing, column)
		}
	}
	if len(existing) > 0 {
		if err := base.EngineTransaction(x, func(sess base.Session) error {
			return base.DropTableColumns(sess, "odm_project_requirement", existing...)
		}); err != nil {
			return fmt.Errorf("删除需求表旧产品字段失败: %w", err)
		}
	}

	// SQLite rebuilds the table when dropping columns and loses the remaining
	// indexes; syncing the final shape restores them on every database.
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(requirementV419)); err != nil {
		return fmt.Errorf("同步需求表结构失败: %w", err)
	}
	return nil
}
