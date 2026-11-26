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

// Shadow structs contain the full current shape of each table so Sync adds
// the new commercial fields without touching unrelated columns.

type projectV417 struct {
	ID int64 `xorm:"pk autoincr"`

	ProjectCode       string    `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	ProjectTypeID     int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProjectName       string    `xorm:"VARCHAR(255) NOT NULL"`
	CustomerID        int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CustomerName      string    `xorm:"VARCHAR(255) NOT NULL"`
	BrandID           int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	OwnerID           int64     `xorm:"NOT NULL INDEX"`
	ProjectStatus     string    `xorm:"VARCHAR(30) NOT NULL INDEX"`
	ProjectStage      string    `xorm:"VARCHAR(30) NOT NULL DEFAULT 'demand' INDEX"`
	ProjectState      string    `xorm:"VARCHAR(30) NOT NULL DEFAULT 'active' INDEX"`
	StageUpdatedAt    time.Time `xorm:"DATETIME"`
	Description       string    `xorm:"TEXT"`
	TargetQuantity    int64     `xorm:"NOT NULL DEFAULT 0"`
	TargetAmountFen   int64     `xorm:"NOT NULL DEFAULT 0"`
	CustomerConfirmed bool      `xorm:"NOT NULL DEFAULT false"`
	PlanStartAt       time.Time `xorm:"DATETIME"`
	PlanEndAt         time.Time `xorm:"DATETIME"`
	IsApproved        bool      `xorm:"NOT NULL DEFAULT true"`
	CreatedBy         int64     `xorm:"NOT NULL"`
	CreatedAt         time.Time `xorm:"created"`
	UpdatedAt         time.Time `xorm:"updated"`

	OpportunityType         string    `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	KickoffAt               time.Time `xorm:"DATETIME"`
	CustomerPainPoints      string    `xorm:"TEXT"`
	AnnualPurchaseAmountFen int64     `xorm:"NOT NULL DEFAULT 0"`
	ExpectedGrossMarginBp   int       `xorm:"NOT NULL DEFAULT 0"`
	TargetLaunchAt          time.Time `xorm:"DATETIME"`
	CooperationBackground   string    `xorm:"TEXT"`
	CloseReason             string    `xorm:"TEXT"`
}

func (projectV417) TableName() string { return "odm_project" }

type customerV417 struct {
	ID int64 `xorm:"pk autoincr"`

	CustomerCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	CustomerName string `xorm:"VARCHAR(255) NOT NULL"`
	Country      string `xorm:"VARCHAR(100)"`
	ContactName  string `xorm:"VARCHAR(100)"`
	ContactPhone string `xorm:"VARCHAR(50)"`
	ContactEmail string `xorm:"VARCHAR(255)"`
	Address      string `xorm:"VARCHAR(500)"`
	OwnerID      int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`

	Status string `xorm:"VARCHAR(20) NOT NULL"`
	Remark string `xorm:"TEXT"`

	CustomerType      string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	CooperationStatus string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	Market            string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Scale             string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`

	IsApproved bool `xorm:"NOT NULL DEFAULT true"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (customerV417) TableName() string { return "odm_customer" }

type brandV417 struct {
	ID int64 `xorm:"pk autoincr"`

	CustomerID  int64  `xorm:"NOT NULL DEFAULT 0 UNIQUE(customer_brand_name) INDEX"`
	BrandName   string `xorm:"VARCHAR(255) NOT NULL UNIQUE(customer_brand_name)"`
	Description string `xorm:"TEXT"`
	LogoURL     string `xorm:"VARCHAR(500)"`
	Positioning string `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`

	Status string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled' INDEX"`

	IsApproved bool `xorm:"NOT NULL DEFAULT true"`

	CreatedBy int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (brandV417) TableName() string { return "odm_brand" }

type requirementV417 struct {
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

func (requirementV417) TableName() string { return "odm_project_requirement" }

type leadV417 struct {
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
}

func (leadV417) TableName() string { return "odm_lead" }

type leadFollowupV417 struct {
	ID             int64     `xorm:"pk autoincr"`
	LeadID         int64     `xorm:"NOT NULL INDEX"`
	Content        string    `xorm:"TEXT NOT NULL"`
	NextStep       string    `xorm:"TEXT"`
	ConversionRate int       `xorm:"NOT NULL DEFAULT -1"`
	StatusBefore   string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	StatusAfter    string    `xorm:"VARCHAR(30) NOT NULL DEFAULT ''"`
	CreatedBy      int64     `xorm:"NOT NULL INDEX"`
	CreatedAt      time.Time `xorm:"created"`
}

func (leadFollowupV417) TableName() string { return "odm_lead_followup" }

func AddODMOpportunityCommercialFields(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(projectV417),
		new(customerV417),
		new(brandV417),
		new(requirementV417),
		new(leadV417),
		new(leadFollowupV417),
	); err != nil {
		return fmt.Errorf("同步机会点、需求、线索商务字段失败: %w", err)
	}
	// Compatibility: copy the old single target quantity onto the annual quantity
	// when the new column is still empty, and keep the two columns aligned.
	if _, err := x.Exec("UPDATE odm_lead SET annual_quantity = target_quantity WHERE annual_quantity = 0 AND target_quantity > 0"); err != nil {
		return fmt.Errorf("回填线索预估年采购量失败: %w", err)
	}
	return nil
}
