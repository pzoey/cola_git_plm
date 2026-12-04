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
	ProjectStageDemand      = "demand"
	ProjectStageAssessment  = "assessment"
	ProjectStageIntention   = "intention"
	ProjectStagePrototyping = "prototyping"
	ProjectStageOrdering    = "ordering"
	ProjectStageDelivery    = "delivery"
	ProjectStageCollection  = "collection"
	ProjectStageClosed      = "closed"

	ProjectStateActive     = "active"
	ProjectStatePaused     = "paused"
	ProjectStateTerminated = "terminated"
	ProjectStateLost       = "lost"
	ProjectStateCompleted  = "completed"

	ProjectStatusPendingFollowup = "pending_followup"
	ProjectStatusNotStarted      = "not_started"
	ProjectStatusInProgress      = "in_progress"
	ProjectStatusCompleted       = "completed"
	ProjectStatusCancelled       = "cancelled"

	ProjectOrderStatusDraft     = "draft"
	ProjectOrderStatusConfirmed = "confirmed"
	ProjectOrderStatusDelivered = "delivered"
	ProjectOrderStatusCancelled = "cancelled"

	ProjectMilestonePending   = "pending"
	ProjectMilestoneCompleted = "completed"
)

// Project is a sales project.
type Project struct {
	ID int64 `xorm:"pk autoincr"`

	ProjectCode             string    `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	ProjectTypeID           int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProjectName             string    `xorm:"VARCHAR(255) NOT NULL"`
	CustomerID              int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CustomerName            string    `xorm:"VARCHAR(255) NOT NULL"`
	BrandID                 int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ProductCategories       string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	OwnerID                 int64     `xorm:"NOT NULL INDEX"`
	ProjectStatus           string    `xorm:"VARCHAR(30) NOT NULL INDEX"`
	ProjectStage            string    `xorm:"VARCHAR(30) NOT NULL DEFAULT 'demand' INDEX"`
	ProjectState            string    `xorm:"VARCHAR(30) NOT NULL DEFAULT 'active' INDEX"`
	StageUpdatedAt          time.Time `xorm:"DATETIME"`
	Description             string    `xorm:"TEXT"`
	TargetQuantity          int64     `xorm:"NOT NULL DEFAULT 0"`
	TargetAmountFen         int64     `xorm:"NOT NULL DEFAULT 0"`
	OpportunityType         string    `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	KickoffAt               time.Time `xorm:"DATETIME"`
	CustomerPainPoints      string    `xorm:"TEXT"`
	AnnualPurchaseAmountFen int64     `xorm:"NOT NULL DEFAULT 0"`
	ExpectedGrossMarginBp   int       `xorm:"NOT NULL DEFAULT 0"`
	TargetLaunchAt          time.Time `xorm:"DATETIME"`
	CooperationBackground   string    `xorm:"TEXT"`
	CloseReason             string    `xorm:"TEXT"`
	CustomerConfirmed       bool      `xorm:"NOT NULL DEFAULT false"`
	PlanStartAt             time.Time `xorm:"DATETIME"`
	PlanEndAt               time.Time `xorm:"DATETIME"`
	IsApproved              bool      `xorm:"NOT NULL DEFAULT true"`
	CreatedBy               int64     `xorm:"NOT NULL"`
	CreatedAt               time.Time `xorm:"created"`
	UpdatedAt               time.Time `xorm:"updated"`
}

func (Project) TableName() string { return "odm_project" }

// ProjectOrder is an order associated with a sales project.
type ProjectOrder struct {
	LeadID             int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CustomerID         int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CustomerName       string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	CustomerPO         string    `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	ContactName        string    `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	ContactPhone       string    `xorm:"VARCHAR(50) NOT NULL DEFAULT ''"`
	ShippingAddress    string    `xorm:"VARCHAR(500) NOT NULL DEFAULT ''"`
	PaymentTerms       string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	ShippingMethod     string    `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	InvoiceType        string    `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	Currency           string    `xorm:"VARCHAR(10) NOT NULL DEFAULT 'CNY'"`
	ExchangeRateMicros int64     `xorm:"NOT NULL DEFAULT 1000000"`
	DepositRateBp      int64     `xorm:"NOT NULL DEFAULT 0"`
	PriceListName      string    `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	FSCNote            string    `xorm:"TEXT"`
	ImportantNote      string    `xorm:"TEXT"`
	CurrencyAmountFen  int64     `xorm:"NOT NULL DEFAULT 0"`
	Revision           int64     `xorm:"NOT NULL DEFAULT 0"`
	ID                 int64     `xorm:"pk autoincr"`
	ProjectID          int64     `xorm:"NOT NULL INDEX"`
	OrderCode          string    `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	OrderName          string    `xorm:"VARCHAR(255)"`
	Quantity           int64     `xorm:"NOT NULL DEFAULT 0"`
	AmountFen          int64     `xorm:"NOT NULL DEFAULT 0"`
	OrderStatus        string    `xorm:"VARCHAR(30) NOT NULL"`
	OrderedAt          time.Time `xorm:"DATETIME"`
	Remark             string    `xorm:"VARCHAR(500)"`
	CreatedBy          int64     `xorm:"NOT NULL"`
	CreatedAt          time.Time `xorm:"created"`
	UpdatedAt          time.Time `xorm:"updated"`
}

func (ProjectOrder) TableName() string { return "odm_project_order" }

type ProjectOrderDelivery struct {
	OrderLineID    int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ShipmentPlanID int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ID             int64     `xorm:"pk autoincr"`
	OrderID        int64     `xorm:"NOT NULL INDEX"`
	DeliveryNo     string    `xorm:"VARCHAR(64)"`
	Quantity       int64     `xorm:"NOT NULL DEFAULT 0"`
	DeliveryAt     time.Time `xorm:"DATETIME"`
	AcceptedAt     time.Time `xorm:"DATETIME"`
	DeliveryStatus string    `xorm:"VARCHAR(24) NOT NULL INDEX"`
	Remark         string    `xorm:"TEXT"`
	CreatedBy      int64     `xorm:"NOT NULL"`
	CreatedAt      time.Time `xorm:"created"`
}

func (ProjectOrderDelivery) TableName() string { return "odm_project_order_delivery" }

type ProjectOrderPayment struct {
	ID            int64     `xorm:"pk autoincr"`
	OrderID       int64     `xorm:"NOT NULL INDEX"`
	AmountFen     int64     `xorm:"NOT NULL DEFAULT 0"`
	PaidAt        time.Time `xorm:"DATETIME"`
	PaymentMethod string    `xorm:"VARCHAR(40)"`
	ReferenceNo   string    `xorm:"VARCHAR(100)"`
	Remark        string    `xorm:"TEXT"`
	CreatedBy     int64     `xorm:"NOT NULL"`
	CreatedAt     time.Time `xorm:"created"`
}

func (ProjectOrderPayment) TableName() string { return "odm_project_order_payment" }

// ProjectProduct links a product to a sales project.
type ProjectProduct struct {
	ID        int64     `xorm:"pk autoincr"`
	ProjectID int64     `xorm:"NOT NULL UNIQUE(project_product)"`
	ProductID int64     `xorm:"NOT NULL INDEX UNIQUE(project_product)"`
	CreatedBy int64     `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
}

func (ProjectProduct) TableName() string { return "odm_project_product" }

// ProjectLog is a follow-up log entry of a sales project.
type ProjectLog struct {
	ID        int64     `xorm:"pk autoincr"`
	ProjectID int64     `xorm:"NOT NULL INDEX"`
	AuthorID  int64     `xorm:"NOT NULL INDEX"`
	Content   string    `xorm:"TEXT NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
}

func (ProjectLog) TableName() string { return "odm_project_log" }

// ProjectLogAttachment is a file attached to a project log.
type ProjectLogAttachment struct {
	ID          int64     `xorm:"pk autoincr"`
	LogID       int64     `xorm:"NOT NULL INDEX"`
	FileName    string    `xorm:"VARCHAR(255) NOT NULL"`
	StorageName string    `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	Size        int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt   time.Time `xorm:"created"`
}

func (ProjectLogAttachment) TableName() string { return "odm_project_log_attachment" }

// ProjectMilestone is a lightweight milestone of a sales project.
type ProjectMilestone struct {
	ID              int64     `xorm:"pk autoincr"`
	ProjectID       int64     `xorm:"NOT NULL INDEX"`
	Title           string    `xorm:"VARCHAR(255) NOT NULL"`
	DueAt           time.Time `xorm:"DATETIME"`
	MilestoneStatus string    `xorm:"VARCHAR(30) NOT NULL INDEX"`
	CompletedAt     time.Time `xorm:"DATETIME"`
	CreatedBy       int64     `xorm:"NOT NULL"`
	CreatedAt       time.Time `xorm:"created"`
	UpdatedAt       time.Time `xorm:"updated"`
}

func (ProjectMilestone) TableName() string { return "odm_project_milestone" }

// ProjectLifecycleLog records stage and lifecycle-state changes independently
// from task, order, and milestone statuses.
type ProjectLifecycleLog struct {
	ID        int64     `xorm:"pk autoincr"`
	ProjectID int64     `xorm:"NOT NULL INDEX"`
	FromStage string    `xorm:"VARCHAR(30)"`
	ToStage   string    `xorm:"VARCHAR(30)"`
	FromState string    `xorm:"VARCHAR(30)"`
	ToState   string    `xorm:"VARCHAR(30)"`
	Note      string    `xorm:"TEXT"`
	ActorID   int64     `xorm:"NOT NULL INDEX"`
	CreatedAt time.Time `xorm:"created INDEX"`
}

func (ProjectLifecycleLog) TableName() string { return "odm_project_lifecycle_log" }

func init() {
	db.RegisterModel(new(Project))
	db.RegisterModel(new(ProjectOrder))
	db.RegisterModel(new(ProjectOrderDelivery))
	db.RegisterModel(new(ProjectOrderPayment))
	db.RegisterModel(new(ProjectProduct))
	db.RegisterModel(new(ProjectLog))
	db.RegisterModel(new(ProjectLogAttachment))
	db.RegisterModel(new(ProjectMilestone))
	db.RegisterModel(new(ProjectLifecycleLog))
}

func GetProjectByID(ctx context.Context, id int64) (*Project, error) {
	if id <= 0 {
		return nil, fmt.Errorf("机会点ID无效")
	}
	project := new(Project)
	has, err := db.GetEngine(ctx).ID(id).Get(project)
	if err != nil {
		return nil, fmt.Errorf("读取机会点失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("机会点不存在")
	}
	return project, nil
}

func GetProjectByCode(ctx context.Context, code string) (*Project, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, fmt.Errorf("机会点编号无效")
	}
	project := new(Project)
	has, err := db.GetEngine(ctx).Where("project_code = ?", code).Get(project)
	if err != nil {
		return nil, fmt.Errorf("读取机会点失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return project, nil
}

// ListProjects returns filtered and paginated sales projects.
func ListProjects(ctx context.Context, keyword, status, stage string, page, pageSize int) ([]*Project, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}

	countQuery := db.GetEngine(ctx).Table("odm_project")
	listQuery := db.GetEngine(ctx).Table("odm_project")

	if keyword = strings.TrimSpace(keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		cond := "(LOWER(project_name) LIKE ? OR LOWER(project_code) LIKE ? OR LOWER(customer_name) LIKE ?)"
		countQuery = countQuery.Where(cond, like, like, like)
		listQuery = listQuery.Where(cond, like, like, like)
	}
	if status = strings.TrimSpace(status); status != "" {
		countQuery = countQuery.Where("project_status = ?", status)
		listQuery = listQuery.Where("project_status = ?", status)
	}
	if stage = strings.TrimSpace(stage); stage != "" {
		countQuery = countQuery.Where("project_stage = ?", stage)
		listQuery = listQuery.Where("project_stage = ?", stage)
	}

	total, err := countQuery.Count(new(Project))
	if err != nil {
		return nil, 0, fmt.Errorf("统计机会点失败: %w", err)
	}

	projects := make([]*Project, 0)
	err = listQuery.Desc("updated_at").Desc("id").
		Limit(pageSize, (page-1)*pageSize).
		Find(&projects)
	if err != nil {
		return nil, 0, fmt.Errorf("查询机会点失败: %w", err)
	}
	return projects, total, nil
}

// ListProjectsForUser applies membership filtering before pagination and counting.
func ListProjectsForUser(ctx context.Context, userID int64, keyword, status, stage string, page, pageSize int, customerIDs ...int64) ([]*Project, int64, error) {
	if userID <= 0 {
		return []*Project{}, 0, nil
	}
	return ListProjectsScoped(ctx, ProjectTeamScopeCond(userID), keyword, status, stage, page, pageSize, customerIDs...)
}

// ProjectTeamScopeCond is the legacy team-visible condition of a user. New
// callers should use services/odm.DataScopeCond and pass the result to the
// Scoped query helpers.
func ProjectTeamScopeCond(userID int64) builder.Cond {
	return builder.In("id", builder.Select("odm_project_team.project_id").
		From("odm_project_team").
		InnerJoin("odm_project_team_member", "odm_project_team_member.project_team_id = odm_project_team.id").
		Where(builder.Eq{"odm_project_team_member.user_id": userID}))
}

// ListProjectsScoped lists projects with the caller's data permission
// condition applied before counting and paging. A nil scope means unrestricted.
func ListProjectsScoped(ctx context.Context, scope builder.Cond, keyword, status, stage string, page, pageSize int, customerIDs ...int64) ([]*Project, int64, error) {
	return ListProjectsWithSpec(ctx, scope, keyword, status, stage, ListSpec{}, page, pageSize, customerIDs...)
}

// ListProjectsWithSpec is ListProjectsScoped with the column header filter
// and sort of the opportunity list.
func ListProjectsWithSpec(ctx context.Context, scope builder.Cond, keyword, status, stage string, spec ListSpec, page, pageSize int, customerIDs ...int64) ([]*Project, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	countQuery := db.GetEngine(ctx).Table("odm_project")
	listQuery := db.GetEngine(ctx).Table("odm_project")
	if scope != nil {
		countQuery = countQuery.Where(scope)
		listQuery = listQuery.Where(scope)
	}
	if len(customerIDs) > 0 && customerIDs[0] > 0 {
		countQuery = countQuery.And("customer_id = ?", customerIDs[0])
		listQuery = listQuery.And("customer_id = ?", customerIDs[0])
	}

	if keyword = strings.TrimSpace(keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		filter := "(LOWER(project_name) LIKE ? OR LOWER(project_code) LIKE ? OR LOWER(customer_name) LIKE ?)"
		countQuery = countQuery.And(filter, like, like, like)
		listQuery = listQuery.And(filter, like, like, like)
	}
	if status = strings.TrimSpace(status); status != "" {
		countQuery = countQuery.And("project_status = ?", status)
		listQuery = listQuery.And("project_status = ?", status)
	}
	if stage = strings.TrimSpace(stage); stage != "" {
		countQuery = countQuery.And("project_stage = ?", stage)
		listQuery = listQuery.And("project_stage = ?", stage)
	}
	total, err := spec.Where(countQuery).Count(new(Project))
	if err != nil {
		return nil, 0, err
	}
	projects := make([]*Project, 0)
	err = spec.Order(spec.Where(listQuery), "updated_at", "id").Limit(pageSize, (page-1)*pageSize).Find(&projects)
	return projects, total, err
}

// CountProjectsForUser counts only current team-visible projects.
func CountProjectsForUser(ctx context.Context, userID int64, status string) (int64, error) {
	if userID <= 0 {
		return 0, nil
	}
	return CountProjectsScoped(ctx, ProjectTeamScopeCond(userID), status)
}

// CountProjectsScoped is the dashboard/statistic entry that respects the
// caller's data permission scope.
func CountProjectsScoped(ctx context.Context, scope builder.Cond, status string) (int64, error) {
	q := db.GetEngine(ctx).Table("odm_project")
	if scope != nil {
		q = q.Where(scope)
	}
	if status != "" {
		q = q.And("project_status = ?", status)
	}
	return q.Count(new(Project))
}

// SumOrdersForUser excludes orders from projects outside the current team.
func SumOrdersForUser(ctx context.Context, userID int64) (int64, int64, error) {
	if userID <= 0 {
		return 0, 0, nil
	}
	return SumOrdersScoped(ctx, ProjectTeamScopeCond(userID))
}

// SumOrdersScoped sums orders whose project is inside the caller's scope.
func SumOrdersScoped(ctx context.Context, projectScope builder.Cond) (int64, int64, error) {
	type totals struct {
		Count  int64 `xorm:"cnt"`
		Amount int64 `xorm:"amount"`
	}
	t := new(totals)
	q := db.GetEngine(ctx).Table("odm_project_order").Select("COUNT(*) AS cnt, COALESCE(SUM(amount_fen), 0) AS amount").Where("order_status <> ?", ProjectOrderStatusCancelled)
	if projectScope != nil {
		q = q.Where(builder.In("project_id", builder.Select("id").From("odm_project").Where(projectScope)))
	}
	_, err := q.Get(t)
	return t.Count, t.Amount, err
}

// ListRecentProjectLogsForUser prevents dashboard log disclosure.
func ListRecentProjectLogsForUser(ctx context.Context, userID int64, limit int) ([]*ProjectLog, error) {
	logs := make([]*ProjectLog, 0)
	if userID <= 0 {
		return logs, nil
	}
	return ListRecentProjectLogsScoped(ctx, ProjectTeamScopeCond(userID), limit)
}

// ListRecentProjectLogsScoped lists recent logs of projects inside the scope.
func ListRecentProjectLogsScoped(ctx context.Context, projectScope builder.Cond, limit int) ([]*ProjectLog, error) {
	logs := make([]*ProjectLog, 0)
	q := db.GetEngine(ctx)
	if projectScope != nil {
		q = q.Where(builder.In("project_id", builder.Select("id").From("odm_project").Where(projectScope)))
	}
	err := q.Desc("created_at").Desc("id").Limit(limit).Find(&logs)
	return logs, err
}

func CountProjects(ctx context.Context, status string) (int64, error) {
	sess := db.GetEngine(ctx).Table("odm_project")
	if status != "" {
		sess = sess.Where("project_status = ?", status)
	}
	total, err := sess.Count(new(Project))
	if err != nil {
		return 0, fmt.Errorf("统计机会点失败: %w", err)
	}
	return total, nil
}

func ListProjectLifecycleLogs(ctx context.Context, projectID int64) ([]*ProjectLifecycleLog, error) {
	items := make([]*ProjectLifecycleLog, 0)
	err := db.GetEngine(ctx).Where("project_id = ?", projectID).Desc("created_at").Desc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询机会点生命周期记录失败: %w", err)
	}
	return items, nil
}

func InsertProjectLifecycleLog(ctx context.Context, item *ProjectLifecycleLog) error {
	_, err := db.GetEngine(ctx).Insert(item)
	if err != nil {
		return fmt.Errorf("保存机会点生命周期记录失败: %w", err)
	}
	return nil
}

func UpdateProjectLifecycle(ctx context.Context, project *Project) error {
	_, err := db.GetEngine(ctx).ID(project.ID).Cols("project_stage", "project_state", "stage_updated_at", "updated_at").Update(project)
	if err != nil {
		return fmt.Errorf("更新机会点生命周期失败: %w", err)
	}
	return nil
}

func InsertProject(ctx context.Context, project *Project) error {
	return db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := db.GetEngine(ctx).Insert(project); err != nil {
			return fmt.Errorf("创建机会点失败: %w", err)
		}
		team := &ProjectTeam{ProjectID: project.ID, TeamLeaderID: project.OwnerID}
		if _, err := db.GetEngine(ctx).Insert(team); err != nil {
			return fmt.Errorf("创建机会点团队失败: %w", err)
		}
		member := &ProjectTeamMember{ProjectTeamID: team.ID, UserID: project.OwnerID, TeamRole: "leader", JoinedAt: time.Now()}
		if _, err := db.GetEngine(ctx).Insert(member); err != nil {
			return fmt.Errorf("创建机会点负责人成员失败: %w", err)
		}
		return nil
	})
}

func SumProjectOrders(ctx context.Context, projectIDs []int64) (map[int64]struct {
	Count, Quantity, AmountFen int64
}, error) {
	result := make(map[int64]struct {
		Count, Quantity, AmountFen int64
	})
	if len(projectIDs) == 0 {
		return result, nil
	}

	type row struct {
		ProjectID int64 `xorm:"project_id"`
		Count     int64 `xorm:"cnt"`
		Quantity  int64 `xorm:"qty"`
		AmountFen int64 `xorm:"amount"`
	}
	rows := make([]*row, 0)
	err := db.GetEngine(ctx).Table("odm_project_order").
		Select("project_id, COUNT(*) AS cnt, SUM(quantity) AS qty, SUM(amount_fen) AS amount").
		In("project_id", projectIDs).
		Where("order_status <> ?", ProjectOrderStatusCancelled).
		GroupBy("project_id").
		Find(&rows)
	if err != nil {
		return nil, fmt.Errorf("汇总机会点订单失败: %w", err)
	}
	for _, item := range rows {
		result[item.ProjectID] = struct {
			Count, Quantity, AmountFen int64
		}{item.Count, item.Quantity, item.AmountFen}
	}
	return result, nil
}

func SumAllOrders(ctx context.Context) (count, amountFen int64, err error) {
	type row struct {
		Count     int64 `xorm:"cnt"`
		AmountFen int64 `xorm:"amount"`
	}
	item := new(row)
	has, err := db.GetEngine(ctx).Table("odm_project_order").
		Select("COUNT(*) AS cnt, COALESCE(SUM(amount_fen),0) AS amount").
		Where("order_status <> ?", ProjectOrderStatusCancelled).
		Get(item)
	if err != nil {
		return 0, 0, fmt.Errorf("汇总订单失败: %w", err)
	}
	if !has {
		return 0, 0, nil
	}
	return item.Count, item.AmountFen, nil
}

func ListProjectOrders(ctx context.Context, projectID int64) ([]*ProjectOrder, error) {
	orders, _, err := ListProjectOrdersPaged(ctx, projectID, 1, 0)
	return orders, err
}

func CountProjectOrders(ctx context.Context, projectID int64) (int64, error) {
	total, err := db.GetEngine(ctx).Where("project_id = ?", projectID).Count(new(ProjectOrder))
	if err != nil {
		return 0, fmt.Errorf("统计机会点订单失败: %w", err)
	}
	return total, nil
}

func ListProjectOrdersPaged(ctx context.Context, projectID int64, page, pageSize int) ([]*ProjectOrder, int64, error) {
	total, err := CountProjectOrders(ctx, projectID)
	if err != nil {
		return nil, 0, err
	}
	orders := make([]*ProjectOrder, 0)
	query := db.GetEngine(ctx).Where("project_id = ?", projectID).Desc("ordered_at").Desc("id")
	if pageSize > 0 {
		if page <= 0 {
			page = 1
		}
		query = query.Limit(pageSize, (page-1)*pageSize)
	}
	if err := query.Find(&orders); err != nil {
		return nil, 0, fmt.Errorf("查询机会点订单失败: %w", err)
	}
	return orders, total, nil
}

func applyProjectOrderListFilters(query db.Engine, projectScope builder.Cond, keyword, status string) db.Engine {
	if projectScope != nil {
		query = query.Where(builder.In("project_id", builder.Select("id").From("odm_project").Where(projectScope)))
	}
	if status = strings.TrimSpace(status); status != "" {
		query = query.Where("order_status = ?", status)
	}
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		query = query.Where("(LOWER(order_code) LIKE ? OR LOWER(order_name) LIKE ? OR LOWER(customer_name) LIKE ? OR LOWER(customer_po) LIKE ?)", like, like, like, like)
	}
	return query
}

// ListProjectOrdersScoped lists orders whose opportunity is inside projectScope.
func ListProjectOrdersScoped(ctx context.Context, projectScope builder.Cond, keyword, status string, page, pageSize int) ([]*ProjectOrder, int64, error) {
	return ListProjectOrdersWithSpec(ctx, projectScope, keyword, status, ListSpec{}, page, pageSize)
}

// ListProjectOrdersWithSpec is ListProjectOrdersScoped with the column header
// filter and sort of the order list.
func ListProjectOrdersWithSpec(ctx context.Context, projectScope builder.Cond, keyword, status string, spec ListSpec, page, pageSize int) ([]*ProjectOrder, int64, error) {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	total, err := spec.Where(applyProjectOrderListFilters(db.GetEngine(ctx).Table("odm_project_order"), projectScope, keyword, status)).Count(new(ProjectOrder))
	if err != nil {
		return nil, 0, fmt.Errorf("统计订单失败: %w", err)
	}
	orders := make([]*ProjectOrder, 0)
	if err := spec.Order(spec.Where(applyProjectOrderListFilters(db.GetEngine(ctx).Table("odm_project_order"), projectScope, keyword, status)), "ordered_at", "id").Limit(pageSize, (page-1)*pageSize).Find(&orders); err != nil {
		return nil, 0, fmt.Errorf("查询订单失败: %w", err)
	}
	return orders, total, nil
}

// ListProjectOrdersByLeadID uses the order header; historical orders may only have line references.
func ListProjectOrdersByLeadID(ctx context.Context, leadID int64) ([]*ProjectOrder, error) {
	orders := make([]*ProjectOrder, 0)
	if leadID <= 0 {
		return orders, nil
	}
	err := db.GetEngine(ctx).Table("odm_project_order").
		Where("lead_id = ? OR (lead_id = 0 AND id IN (SELECT order_id FROM odm_project_order_line WHERE lead_id = ?))", leadID, leadID).
		Desc("ordered_at").Desc("id").
		Find(&orders)
	if err != nil {
		return nil, fmt.Errorf("查询线索订单失败: %w", err)
	}
	return orders, nil
}

func CountProjectOrdersByLeadID(ctx context.Context, leadID int64) (int64, error) {
	if leadID <= 0 {
		return 0, nil
	}
	total, err := db.GetEngine(ctx).Table("odm_project_order").
		Where("lead_id = ? OR (lead_id = 0 AND id IN (SELECT order_id FROM odm_project_order_line WHERE lead_id = ?))", leadID, leadID).
		Count(new(ProjectOrder))
	if err != nil {
		return 0, fmt.Errorf("统计线索订单失败: %w", err)
	}
	return total, nil
}

// GetProjectsByIDs returns a map of projects keyed by id.
func GetProjectsByIDs(ctx context.Context, ids []int64) (map[int64]*Project, error) {
	result := make(map[int64]*Project, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	items := make([]*Project, 0, len(ids))
	if err := db.GetEngine(ctx).In("id", ids).Find(&items); err != nil {
		return nil, fmt.Errorf("批量读取机会点失败: %w", err)
	}
	for _, item := range items {
		result[item.ID] = item
	}
	return result, nil
}

func GetProjectOrderByID(ctx context.Context, id int64) (*ProjectOrder, error) {
	if id <= 0 {
		return nil, fmt.Errorf("订单ID无效")
	}
	item := new(ProjectOrder)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取订单失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("订单不存在")
	}
	return item, nil
}
func ListOrderDeliveries(ctx context.Context, orderIDs []int64) (map[int64][]*ProjectOrderDelivery, error) {
	result := make(map[int64][]*ProjectOrderDelivery)
	if len(orderIDs) == 0 {
		return result, nil
	}
	items := make([]*ProjectOrderDelivery, 0)
	if err := db.GetEngine(ctx).In("order_id", orderIDs).Desc("delivery_at").Desc("id").Find(&items); err != nil {
		return nil, fmt.Errorf("查询订单交付记录失败: %w", err)
	}
	for _, item := range items {
		result[item.OrderID] = append(result[item.OrderID], item)
	}
	return result, nil
}
func InsertOrderDelivery(ctx context.Context, item *ProjectOrderDelivery) error {
	_, err := db.GetEngine(ctx).Insert(item)
	if err != nil {
		return fmt.Errorf("保存订单交付记录失败: %w", err)
	}
	return nil
}
func ListOrderPayments(ctx context.Context, orderIDs []int64) (map[int64][]*ProjectOrderPayment, error) {
	result := make(map[int64][]*ProjectOrderPayment)
	if len(orderIDs) == 0 {
		return result, nil
	}
	items := make([]*ProjectOrderPayment, 0)
	if err := db.GetEngine(ctx).In("order_id", orderIDs).Desc("paid_at").Desc("id").Find(&items); err != nil {
		return nil, fmt.Errorf("查询订单收款记录失败: %w", err)
	}
	for _, item := range items {
		result[item.OrderID] = append(result[item.OrderID], item)
	}
	return result, nil
}
func InsertOrderPayment(ctx context.Context, item *ProjectOrderPayment) error {
	_, err := db.GetEngine(ctx).Insert(item)
	if err != nil {
		return fmt.Errorf("保存订单收款记录失败: %w", err)
	}
	return nil
}

func InsertProjectOrder(ctx context.Context, order *ProjectOrder) error {
	_, err := db.GetEngine(ctx).Insert(order)
	if err != nil {
		return fmt.Errorf("创建订单失败: %w", err)
	}
	return nil
}

func ListProjectProductIDs(ctx context.Context, projectID int64) ([]int64, error) {
	ids, _, err := ListProjectProductIDsPaged(ctx, projectID, 1, 0)
	return ids, err
}

func CountProjectProducts(ctx context.Context, projectID int64) (int64, error) {
	total, err := db.GetEngine(ctx).Where("project_id = ?", projectID).Count(new(ProjectProduct))
	if err != nil {
		return 0, fmt.Errorf("统计机会点关联产品失败: %w", err)
	}
	return total, nil
}

func ListProjectProductIDsPaged(ctx context.Context, projectID int64, page, pageSize int) ([]int64, int64, error) {
	total, err := CountProjectProducts(ctx, projectID)
	if err != nil {
		return nil, 0, err
	}
	links := make([]*ProjectProduct, 0)
	query := db.GetEngine(ctx).Where("project_id = ?", projectID).Asc("id")
	if pageSize > 0 {
		if page <= 0 {
			page = 1
		}
		query = query.Limit(pageSize, (page-1)*pageSize)
	}
	if err := query.Find(&links); err != nil {
		return nil, 0, fmt.Errorf("查询机会点关联产品失败: %w", err)
	}
	ids := make([]int64, 0, len(links))
	for _, link := range links {
		ids = append(ids, link.ProductID)
	}
	return ids, total, nil
}

func GetProjectProduct(ctx context.Context, projectID, productID int64) (*ProjectProduct, error) {
	link := new(ProjectProduct)
	has, err := db.GetEngine(ctx).Where("project_id = ? AND product_id = ?", projectID, productID).Get(link)
	if err != nil {
		return nil, fmt.Errorf("读取机会点产品关联失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return link, nil
}

func InsertProjectProduct(ctx context.Context, link *ProjectProduct) error {
	_, err := db.GetEngine(ctx).Insert(link)
	if err != nil {
		return fmt.Errorf("关联产品失败: %w", err)
	}
	return nil
}

func DeleteProjectProduct(ctx context.Context, projectID, productID int64) error {
	_, err := db.GetEngine(ctx).Where("project_id = ? AND product_id = ?", projectID, productID).Delete(new(ProjectProduct))
	if err != nil {
		return fmt.Errorf("取消产品关联失败: %w", err)
	}
	return nil
}

func ListProjectLogs(ctx context.Context, projectID int64) ([]*ProjectLog, error) {
	logs, _, err := ListProjectLogsPaged(ctx, projectID, 1, 0)
	return logs, err
}

func CountProjectLogs(ctx context.Context, projectID int64) (int64, error) {
	total, err := db.GetEngine(ctx).Where("project_id = ?", projectID).Count(new(ProjectLog))
	if err != nil {
		return 0, fmt.Errorf("统计机会点跟进日志失败: %w", err)
	}
	return total, nil
}

func ListProjectLogsPaged(ctx context.Context, projectID int64, page, pageSize int) ([]*ProjectLog, int64, error) {
	total, err := CountProjectLogs(ctx, projectID)
	if err != nil {
		return nil, 0, err
	}
	logs := make([]*ProjectLog, 0)
	query := db.GetEngine(ctx).Where("project_id = ?", projectID).Desc("created_at").Desc("id")
	if pageSize > 0 {
		if page <= 0 {
			page = 1
		}
		query = query.Limit(pageSize, (page-1)*pageSize)
	}
	if err := query.Find(&logs); err != nil {
		return nil, 0, fmt.Errorf("查询机会点跟进日志失败: %w", err)
	}
	return logs, total, nil
}

func InsertProjectLog(ctx context.Context, logEntry *ProjectLog) error {
	_, err := db.GetEngine(ctx).Insert(logEntry)
	if err != nil {
		return fmt.Errorf("创建跟进日志失败: %w", err)
	}
	return nil
}

func ListRecentProjectLogs(ctx context.Context, limit int) ([]*ProjectLog, error) {
	if limit <= 0 {
		limit = 8
	}
	logs := make([]*ProjectLog, 0)
	err := db.GetEngine(ctx).Desc("created_at").Desc("id").Limit(limit).Find(&logs)
	if err != nil {
		return nil, fmt.Errorf("查询最近跟进日志失败: %w", err)
	}
	return logs, nil
}

func GetProjectLogByID(ctx context.Context, logID int64) (*ProjectLog, error) {
	item := new(ProjectLog)
	has, err := db.GetEngine(ctx).ID(logID).Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取跟进日志失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("跟进日志不存在")
	}
	return item, nil
}

func ListLogAttachments(ctx context.Context, logIDs []int64) (map[int64][]*ProjectLogAttachment, error) {
	result := make(map[int64][]*ProjectLogAttachment)
	if len(logIDs) == 0 {
		return result, nil
	}
	items := make([]*ProjectLogAttachment, 0)
	err := db.GetEngine(ctx).In("log_id", logIDs).Asc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询跟进附件失败: %w", err)
	}
	for _, item := range items {
		result[item.LogID] = append(result[item.LogID], item)
	}
	return result, nil
}

func GetProjectLogAttachment(ctx context.Context, id int64) (*ProjectLogAttachment, error) {
	item := new(ProjectLogAttachment)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取跟进附件失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("附件不存在")
	}
	return item, nil
}

func InsertProjectLogAttachment(ctx context.Context, item *ProjectLogAttachment) error {
	_, err := db.GetEngine(ctx).Insert(item)
	if err != nil {
		return fmt.Errorf("保存跟进附件失败: %w", err)
	}
	return nil
}

func ListProjectMilestones(ctx context.Context, projectID int64) ([]*ProjectMilestone, error) {
	items := make([]*ProjectMilestone, 0)
	err := db.GetEngine(ctx).Where("project_id = ?", projectID).
		Asc("due_at").Asc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询机会点里程碑失败: %w", err)
	}
	return items, nil
}

func InsertProjectMilestone(ctx context.Context, item *ProjectMilestone) error {
	_, err := db.GetEngine(ctx).Insert(item)
	if err != nil {
		return fmt.Errorf("创建机会点里程碑失败: %w", err)
	}
	return nil
}

func GetProjectMilestoneByID(ctx context.Context, id int64) (*ProjectMilestone, error) {
	item := new(ProjectMilestone)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("读取机会点里程碑失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("机会点里程碑不存在")
	}
	return item, nil
}

func UpdateProjectMilestone(ctx context.Context, item *ProjectMilestone) error {
	_, err := db.GetEngine(ctx).ID(item.ID).
		Cols("milestone_status", "completed_at", "updated_at").
		Update(item)
	if err != nil {
		return fmt.Errorf("更新机会点里程碑失败: %w", err)
	}
	return nil
}

func UpdateProjectStageOnly(ctx context.Context, project *Project) error {
	_, err := db.GetEngine(ctx).ID(project.ID).Cols("project_stage", "stage_updated_at", "updated_at").Update(project)
	if err != nil {
		return fmt.Errorf("更新机会点阶段失败: %w", err)
	}
	return nil
}

func UpdateProjectAdvanceFields(ctx context.Context, project *Project) error {
	_, err := db.GetEngine(ctx).ID(project.ID).Cols("target_quantity", "target_amount_fen", "customer_confirmed", "updated_at").Update(project)
	if err != nil {
		return fmt.Errorf("更新机会点字段失败: %w", err)
	}
	return nil
}
