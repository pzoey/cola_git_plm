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

	RequirementPriorityLow    = "low"
	RequirementPriorityNormal = "normal"
	RequirementPriorityHigh   = "high"
	RequirementPriorityUrgent = "urgent"

	// RequirementNatureNew and RequirementNatureChange are the only values
	// of ProjectRequirement.Nature (PRD §26.7). Existing rows default to new.
	RequirementNatureNew    = "new"
	RequirementNatureChange = "change"
)

// RequirementPriorities lists the priority values in display order.
var RequirementPriorities = []string{RequirementPriorityLow, RequirementPriorityNormal, RequirementPriorityHigh, RequirementPriorityUrgent}

type ProjectRequirement struct {
	ID                 int64  `xorm:"pk autoincr"`
	RequirementCode    string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	CustomerID         int64  `xorm:"NOT NULL INDEX"`
	ProjectID          int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProductVersionID   int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Title              string `xorm:"VARCHAR(255) NOT NULL"`
	Description        string `xorm:"TEXT"`
	DescriptionFormat  string `xorm:"VARCHAR(16) NOT NULL DEFAULT 'plain'"`
	ExpectedResult     string `xorm:"TEXT"`
	AcceptanceCriteria string `xorm:"TEXT"`
	// RequirementType keeps the category name for existing readers; the
	// stable category reference is RequirementTypeID (T03).
	RequirementType string `xorm:"VARCHAR(100) INDEX"`
	// RequirementTypeID is the requirement category (odm_work_item_type.id).
	// It is fixed after creation (PRD §24.2).
	RequirementTypeID int64 `xorm:"'work_item_type_id' NOT NULL DEFAULT 0 INDEX"`
	// SchemaVersion is the category schema version ExtJSON was saved with; 0
	// means the category had no active schema and the record has no extension
	// fields. A record keeps its version for display and edit.
	SchemaVersion int `xorm:"NOT NULL DEFAULT 0"`
	// ExtJSON holds the category extension fields, validated on the server
	// against SchemaVersion.
	ExtJSON string `xorm:"TEXT"`
	// Nature is new or change (PRD §26.7). Existing records default to new.
	Nature string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'new' INDEX"`
	// SourceRequirementID is the original requirement of a change; 0 for a
	// new requirement.
	SourceRequirementID   int64     `xorm:"'source_work_item_id' NOT NULL DEFAULT 0 INDEX"`
	Priority              string    `xorm:"VARCHAR(20) NOT NULL DEFAULT 'normal' INDEX"`
	ExpectedCompletionAt  time.Time `xorm:"DATETIME"`
	OwnerID               int64     `xorm:"NOT NULL INDEX"`
	Status                string    `xorm:"VARCHAR(30) NOT NULL INDEX"`
	InternalReviewStatus  string    `xorm:"VARCHAR(30) NOT NULL DEFAULT 'not_started'"`
	CustomerConfirmStatus string    `xorm:"VARCHAR(30) NOT NULL DEFAULT 'unconfirmed'"`
	SourceType            string    `xorm:"VARCHAR(30) NOT NULL DEFAULT 'manual' INDEX"`
	SourceMailMessageID   int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SourceNote            string    `xorm:"VARCHAR(500)"`
	IsApproved            bool      `xorm:"NOT NULL DEFAULT true"`
	CreatedBy             int64     `xorm:"NOT NULL INDEX"`
	UpdatedBy             int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt             time.Time `xorm:"created"`
	UpdatedAt             time.Time `xorm:"updated"`
}

func (ProjectRequirement) TableName() string { return "odm_work_item" }

// WorkItem is the current name of the internal business object previously
// called ProjectRequirement. The previous type name is kept so existing
// call sites continue to compile.
type WorkItem = ProjectRequirement

// PriorityLabel returns the Chinese label of the requirement priority.
func (r *ProjectRequirement) PriorityLabel() string { return RequirementPriorityLabel(r.Priority) }

// NatureLabel returns the Chinese label of the requirement nature.
func (r *ProjectRequirement) NatureLabel() string { return RequirementNatureLabel(r.Nature) }

// IsChange reports whether this requirement is a change of an earlier one.
func (r *ProjectRequirement) IsChange() bool {
	return r != nil && r.Nature == RequirementNatureChange
}

// ExpectedCompletionDate returns the expected completion date as YYYY-MM-DD,
// or an empty string when it is not set.
func (r *ProjectRequirement) ExpectedCompletionDate() string {
	if r.ExpectedCompletionAt.IsZero() {
		return ""
	}
	return r.ExpectedCompletionAt.Format("2006-01-02")
}

func IsValidRequirementNature(nature string) bool {
	return nature == RequirementNatureNew || nature == RequirementNatureChange
}

func RequirementNatureLabel(nature string) string {
	switch nature {
	case RequirementNatureChange:
		return "变更"
	case RequirementNatureNew, "":
		return "新增"
	default:
		return nature
	}
}

func IsValidRequirementPriority(priority string) bool {
	for _, item := range RequirementPriorities {
		if item == priority {
			return true
		}
	}
	return false
}

func RequirementPriorityLabel(priority string) string {
	switch priority {
	case RequirementPriorityLow:
		return "低"
	case RequirementPriorityHigh:
		return "高"
	case RequirementPriorityUrgent:
		return "紧急"
	case RequirementPriorityNormal, "":
		return "中"
	default:
		return priority
	}
}

type RequirementFollowup struct {
	ID                  int64     `xorm:"pk autoincr"`
	RequirementID       int64     `xorm:"'work_item_id' NOT NULL INDEX"`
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

func (RequirementFollowup) TableName() string { return "odm_work_item_followup" }

type RequirementConfirmation struct {
	ID               int64     `xorm:"pk autoincr"`
	RequirementID    int64     `xorm:"'work_item_id' NOT NULL INDEX"`
	ConfirmationType string    `xorm:"VARCHAR(30) NOT NULL INDEX"`
	Conclusion       string    `xorm:"VARCHAR(30) NOT NULL"`
	Snapshot         string    `xorm:"TEXT"`
	Evidence         string    `xorm:"TEXT"`
	Remark           string    `xorm:"TEXT"`
	ConfirmedBy      int64     `xorm:"NOT NULL INDEX"`
	ConfirmedAt      time.Time `xorm:"DATETIME"`
	CreatedAt        time.Time `xorm:"created"`
}

func (RequirementConfirmation) TableName() string { return "odm_work_item_confirmation" }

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
	// WithoutLead keeps only requirements with no lead link yet (historical
	// requirements that may still be assigned to one lead, PRD §24.7).
	WithoutLead bool
	// Scope is the unified data permission condition built by
	// services/odm.DataScopeCond. When it is set, UserID no longer restricts
	// the query.
	Scope    builder.Cond
	Page     int
	PageSize int
	// ListSpec carries the column header filters and sort of the
	// standalone work item list.
	ListSpec
}

func ListProjectRequirements(ctx context.Context, opts RequirementListOptions) ([]*ProjectRequirement, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}
	countQuery := db.GetEngine(ctx).Table("odm_work_item")
	listQuery := db.GetEngine(ctx).Table("odm_work_item")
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
	if opts.WithoutLead {
		condition := "id NOT IN (SELECT work_item_id FROM odm_work_item_lead)"
		countQuery = countQuery.And(condition)
		listQuery = listQuery.And(condition)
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
	total, err := opts.ListSpec.Where(countQuery).Count(new(ProjectRequirement))
	if err != nil {
		return nil, 0, fmt.Errorf("统计需求失败: %w", err)
	}
	items := make([]*ProjectRequirement, 0)
	err = opts.ListSpec.Order(opts.ListSpec.Where(listQuery), "updated_at", "id").Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).Find(&items)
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
	err := db.GetEngine(ctx).Where("work_item_id = ?", requirementID).Desc("contacted_at").Desc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询需求跟进失败: %w", err)
	}
	return items, nil
}

// ListRequirementFollowupsPage is one page of ListRequirementFollowups, newest
// first, with the total count (T16: the「跟进记录」tab of the requirement detail).
func ListRequirementFollowupsPage(ctx context.Context, requirementID int64, page, pageSize int) ([]*RequirementFollowup, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	total, err := db.GetEngine(ctx).Where("work_item_id = ?", requirementID).Count(new(RequirementFollowup))
	if err != nil {
		return nil, 0, fmt.Errorf("统计需求跟进失败: %w", err)
	}
	items := make([]*RequirementFollowup, 0)
	err = db.GetEngine(ctx).Where("work_item_id = ?", requirementID).Desc("contacted_at").Desc("id").Limit(pageSize, (page-1)*pageSize).Find(&items)
	if err != nil {
		return nil, 0, fmt.Errorf("查询需求跟进失败: %w", err)
	}
	return items, total, nil
}

func ListRequirementConfirmations(ctx context.Context, requirementID int64) ([]*RequirementConfirmation, error) {
	items := make([]*RequirementConfirmation, 0)
	err := db.GetEngine(ctx).Where("work_item_id = ?", requirementID).Desc("confirmed_at").Desc("id").Find(&items)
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
