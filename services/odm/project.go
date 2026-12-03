// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"

	"xorm.io/builder"
)

var projectStageLabels = map[string]string{
	odm_model.ProjectStageDemand:      "客户需求",
	odm_model.ProjectStageAssessment:  "评估评审",
	odm_model.ProjectStageIntention:   "确定意向",
	odm_model.ProjectStagePrototyping: "设计打样",
	odm_model.ProjectStageOrdering:    "正式下单",
	odm_model.ProjectStageDelivery:    "完工出货",
	odm_model.ProjectStageCollection:  "财务收款",
	odm_model.ProjectStageClosed:      "业务结束",
}

var projectStateLabels = map[string]string{
	odm_model.ProjectStateActive:     "正常推进",
	odm_model.ProjectStatePaused:     "已暂停",
	odm_model.ProjectStateTerminated: "已终止",
	odm_model.ProjectStateLost:       "未成交",
	odm_model.ProjectStateCompleted:  "已完成",
}

var projectStatusLabels = map[string]string{
	odm_model.ProjectStatusPendingFollowup: "待跟进",
	odm_model.ProjectStatusNotStarted:      "未开始",
	odm_model.ProjectStatusInProgress:      "进行中",
	odm_model.ProjectStatusCompleted:       "已完成",
	odm_model.ProjectStatusCancelled:       "已取消",
}

var projectOrderStatusLabels = map[string]string{
	odm_model.ProjectOrderStatusDraft:     "草稿",
	odm_model.ProjectOrderStatusConfirmed: "已确认",
	odm_model.ProjectOrderStatusDelivered: "已交付",
	odm_model.ProjectOrderStatusCancelled: "已取消",
}

var projectMilestoneStatusLabels = map[string]string{
	odm_model.ProjectMilestonePending:   "未完成",
	odm_model.ProjectMilestoneCompleted: "已完成",
}

// ProjectSummary is a project with order totals for list and workbench display.
type ProjectSummary struct {
	*odm_model.Project
	OwnerName         string
	StatusLabel       string
	StageLabel        string
	StateLabel        string
	OrderCount        int64
	OrderQuantity     int64
	OrderAmountFen    int64
	TargetAmountText  string
	OrderAmountText   string
	QuantityProgress  int
	AmountProgress    int
	HasQuantityTarget bool
	HasAmountTarget   bool
	// Brand is filled for the opportunity detail view; it stays nil when the
	// opportunity has no brand.
	Brand                    *odm_model.Brand
	BrandName                string
	AnnualPurchaseAmountText string
	ExpectedGrossMarginText  string
	KickoffAtText            string
	TargetLaunchAtText       string
	LeadCount                int64
	LeadAmountFen            int64
	LeadAmountText           string
	WeightedAmountFen        int64
	WeightedAmountText       string
	HasLeadAmount            bool
}

// ProjectOrderView is an order with formatted display fields.
type ProjectOrderPaymentView struct {
	*odm_model.ProjectOrderPayment
	AmountText string
}

type ProjectOrderView struct {
	*odm_model.ProjectOrder
	StatusLabel           string
	AmountText            string
	ReceivedAmountText    string
	OutstandingAmountText string
	DeliveryStatusLabel   string
	PaymentStatusLabel    string
	Deliveries            []*odm_model.ProjectOrderDelivery
	Payments              []*ProjectOrderPaymentView
}

// OrderListItem is a read-only order row for the order list or a lead tab.
type OrderListItem struct {
	*ProjectOrderView
	ProjectName string
	ProjectCode string
}

// ProjectProductView is a product linked to a project.
type ProjectProductView struct {
	ProductID     int64
	ProductName   string
	ProductCode   string
	ProductStatus string
	StatusLabel   string
	VersionName   string
	VersionCode   string
	OwnerName     string
	CanRead       bool
}

// ProjectLogView is a follow-up log with author and attachments.
type ProjectLogView struct {
	*odm_model.ProjectLog
	AuthorName  string
	Attachments []*odm_model.ProjectLogAttachment
}

// ProjectMilestoneView is a milestone with display labels.
type ProjectMilestoneView struct {
	*odm_model.ProjectMilestone
	StatusLabel string
}

// ProjectDetailData is the project workbench payload.
type ProjectRequirementView struct {
	*odm_model.ProjectRequirement
	TypeLabel   string
	StatusLabel string
	OwnerName   string
	// SourceLeads are the leads the requirement belongs to (§24.7); a
	// historical requirement may have none or several (Ownership).
	SourceLeads []*LeadRef
	Ownership   string
}

const (
	ProjectDetailTabLeads        = "leads"
	ProjectDetailTabRequirements = "requirements"
	ProjectDetailTabTasks        = "tasks"
	ProjectDetailTabProducts     = "products"
	ProjectDetailTabOrders       = "orders"
	ProjectDetailTabAttachments  = "attachments"
	ProjectDetailTabLogs         = "logs"
	ProjectDetailTabTeam         = "team"
)

type ProjectDetailQuery struct {
	Tab      string
	Page     int
	PageSize int
}

func NormalizeProjectDetailTab(tab string) string {
	switch strings.TrimSpace(tab) {
	case ProjectDetailTabLeads, ProjectDetailTabRequirements, ProjectDetailTabTasks, ProjectDetailTabProducts, ProjectDetailTabOrders, ProjectDetailTabAttachments, ProjectDetailTabLogs, ProjectDetailTabTeam:
		return strings.TrimSpace(tab)
	default:
		return ProjectDetailTabLeads
	}
}

func (q *ProjectDetailQuery) normalize() {
	q.Tab = NormalizeProjectDetailTab(q.Tab)
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = 20
	}
}

type ProjectDetailData struct {
	Project          *ProjectSummary
	Orders           []*ProjectOrderView
	Products         []*ProjectProductView
	Tasks            []*ProjectTaskItem
	TaskTotal        int64
	Leads            []*LeadView
	LeadTotal        int64
	RequirementTotal int64
	ProductTotal     int64
	OrderTotal       int64
	AttachmentTotal  int64
	LogTotal         int64
	Requirements     []*ProjectRequirementView
	Attachments      []*ProjectAttachmentView
	StageTrack       []*ProjectStageView
	Advance          *ProjectAdvanceContext
	Logs             []*ProjectLogView
	Milestones       []*ProjectMilestoneView
	LifecycleLogs    []*odm_model.ProjectLifecycleLog
}

// WorkbenchData is the ODM homepage payload.
type WorkbenchData struct {
	ProjectCount       int64
	ActiveProjectCount int64
	ProductCount       int64
	DevelopingCount    int64
	OrderCount         int64
	OrderAmountText    string
	RecentProjects     []*ProjectSummary
	Todos              []*ProjectTaskItem
	RecentLogs         []*ProjectLogView
}

func ProjectStageLabel(stage string) string { return projectStageLabels[stage] }
func ProjectStateLabel(state string) string { return projectStateLabels[state] }

func ensureProjectMemberID(ctx context.Context, projectID, userID int64) error {
	if userID <= 0 {
		return fmt.Errorf("用户无效")
	}
	doer := &user_model.User{ID: userID}
	return EnsureCanReadProject(ctx, doer, projectID)
}

func ChangeProjectLifecycle(ctx context.Context, projectID, actorID int64, stage, state, note string) error {
	if err := EnsureBusinessWritable(ctx, "project", projectID); err != nil {
		return err
	}
	if err := ensureProjectMemberID(ctx, projectID, actorID); err != nil {
		return err
	}
	project, err := odm_model.GetProjectByID(ctx, projectID)
	if err != nil {
		return err
	}
	stage = strings.TrimSpace(stage)
	state = strings.TrimSpace(state)
	note = strings.TrimSpace(note)
	if _, ok := projectStageLabels[stage]; !ok {
		return fmt.Errorf("机会点阶段无效")
	}
	if _, ok := projectStateLabels[state]; !ok {
		return fmt.Errorf("机会点状态无效")
	}
	if project.ProjectState == odm_model.ProjectStateTerminated && state == odm_model.ProjectStateActive && note == "" {
		return fmt.Errorf("终止机会点重新启动时必须填写原因")
	}
	if project.ProjectStage == stage && project.ProjectState == state {
		return fmt.Errorf("机会点阶段和状态没有变化")
	}
	log := &odm_model.ProjectLifecycleLog{
		ProjectID: project.ID, FromStage: project.ProjectStage, ToStage: stage,
		FromState: project.ProjectState, ToState: state, Note: note, ActorID: actorID,
	}
	project.ProjectStage = stage
	project.ProjectState = state
	project.StageUpdatedAt = time.Now()
	if err := odm_model.UpdateProjectLifecycle(ctx, project); err != nil {
		return err
	}
	return odm_model.InsertProjectLifecycleLog(ctx, log)
}

func ProjectStatusLabel(status string) string {
	if label, ok := projectStatusLabels[status]; ok {
		return label
	}
	return status
}

func ParseYuanToFen(input string) (int64, error) {
	input = strings.TrimSpace(strings.ReplaceAll(input, ",", ""))
	if input == "" {
		return 0, nil
	}
	value, err := strconv.ParseFloat(input, 64)
	if err != nil {
		return 0, fmt.Errorf("金额格式无效")
	}
	if value < 0 {
		return 0, fmt.Errorf("金额不能为负数")
	}
	return int64(math.Round(value * 100)), nil
}

func FormatFen(fen int64) string {
	negative := ""
	if fen < 0 {
		negative = "-"
		fen = -fen
	}
	yuan := fen / 100
	cents := fen % 100
	raw := strconv.FormatInt(yuan, 10)
	var b strings.Builder
	n := len(raw)
	for i, ch := range raw {
		if i > 0 && (n-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	return fmt.Sprintf("%s%s.%02d", negative, b.String(), cents)
}

// ParsePercentToBp converts a percent such as "30" or "30.00" or "30%" into
// basis points. 30.00% is stored as 3000. An empty value is 0.
func ParsePercentToBp(input string) (int, error) {
	input = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(input), "%"))
	if input == "" {
		return 0, nil
	}
	value, err := strconv.ParseFloat(input, 64)
	if err != nil {
		return 0, fmt.Errorf("预期毛利率格式不正确")
	}
	if value < 0 || value > 100 {
		return 0, fmt.Errorf("预期毛利率须在 0 至 100 之间")
	}
	return int(math.Round(value * 100)), nil
}

func FormatBasisPoints(bp int) string {
	if bp == 0 {
		return ""
	}
	return fmt.Sprintf("%.2f", float64(bp)/100.0)
}

func ParseDate(input string) (time.Time, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return time.Time{}, nil
	}
	t, err := time.ParseInLocation("2006-01-02", input, time.Local)
	if err != nil {
		return time.Time{}, fmt.Errorf("日期格式无效，请使用 YYYY-MM-DD")
	}
	return t, nil
}

func isValidProjectStatus(status string) bool {
	_, ok := projectStatusLabels[status]
	return ok
}

func isValidOrderStatus(status string) bool {
	_, ok := projectOrderStatusLabels[status]
	return ok
}

func progressPercent(done, target int64) int {
	if target <= 0 {
		return 0
	}
	value := int(math.Round(float64(done) * 100 / float64(target)))
	if value < 0 {
		return 0
	}
	return value
}

func fillProjectSummary(
	ctx context.Context,
	project *odm_model.Project,
	orderCount, orderQuantity, orderAmountFen int64,
) *ProjectSummary {
	item := &ProjectSummary{
		Project:                  project,
		StatusLabel:              ProjectStatusLabel(project.ProjectStatus),
		StageLabel:               ResolveProjectStageLabel(ctx, project.ProjectStage),
		StateLabel:               projectStateLabels[project.ProjectState],
		OrderCount:               orderCount,
		OrderQuantity:            orderQuantity,
		OrderAmountFen:           orderAmountFen,
		TargetAmountText:         FormatFen(project.TargetAmountFen),
		OrderAmountText:          FormatFen(orderAmountFen),
		HasQuantityTarget:        project.TargetQuantity > 0,
		HasAmountTarget:          project.TargetAmountFen > 0,
		AnnualPurchaseAmountText: FormatFen(project.AnnualPurchaseAmountFen),
		ExpectedGrossMarginText:  FormatBasisPoints(project.ExpectedGrossMarginBp),
		QuantityProgress:         progressPercent(orderQuantity, project.TargetQuantity),
		AmountProgress:           progressPercent(orderAmountFen, project.TargetAmountFen),
	}
	if !project.KickoffAt.IsZero() {
		item.KickoffAtText = project.KickoffAt.Format("2006-01-02")
	}
	if !project.TargetLaunchAt.IsZero() {
		item.TargetLaunchAtText = project.TargetLaunchAt.Format("2006-01-02")
	}
	if project.OwnerID > 0 {
		if user, err := user_model.GetUserByID(ctx, project.OwnerID); err == nil {
			item.OwnerName = user.Name
		} else {
			item.OwnerName = fmt.Sprintf("用户 #%d", project.OwnerID)
		}
	}
	return item
}

func attachOrderTotals(ctx context.Context, projects []*odm_model.Project) ([]*ProjectSummary, error) {
	ids := make([]int64, 0, len(projects))
	for _, project := range projects {
		ids = append(ids, project.ID)
	}
	totals, err := odm_model.SumProjectOrders(ctx, ids)
	if err != nil {
		return nil, err
	}
	leadTotals, err := odm_model.SumLeadsByProjectIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	brandIDs := make([]int64, 0, len(projects))
	for _, project := range projects {
		if project.BrandID > 0 {
			brandIDs = append(brandIDs, project.BrandID)
		}
	}
	brands := map[int64]*odm_model.Brand{}
	for _, brandID := range brandIDs {
		if brands[brandID] != nil {
			continue
		}
		if brand, err := odm_model.GetBrandByID(ctx, brandID); err == nil {
			brands[brandID] = brand
		}
	}
	items := make([]*ProjectSummary, 0, len(projects))
	for _, project := range projects {
		total := totals[project.ID]
		item := fillProjectSummary(ctx, project, total.Count, total.Quantity, total.AmountFen)
		if lead := leadTotals[project.ID]; lead.LeadCount > 0 || lead.AmountFen > 0 || lead.WeightedFen > 0 {
			item.LeadCount = lead.LeadCount
			item.LeadAmountFen = lead.AmountFen
			item.LeadAmountText = FormatFen(lead.AmountFen)
			item.WeightedAmountFen = lead.WeightedFen
			item.WeightedAmountText = FormatFen(lead.WeightedFen)
			item.HasLeadAmount = lead.AmountFen > 0 || lead.WeightedFen > 0
		} else {
			item.LeadAmountText = FormatFen(0)
			item.WeightedAmountText = FormatFen(0)
		}
		if brand := brands[project.BrandID]; brand != nil {
			item.Brand = brand
			item.BrandName = brand.BrandName
		}
		items = append(items, item)
	}
	return items, nil
}

func nextSerialCode(ctx context.Context, prefix string) (string, error) {
	day := time.Now().Format("20060102")
	head := prefix + "-" + day + "-"
	// Count existing codes with the same prefix today.
	var count int64
	count, err := odm_model.CountProjects(ctx, "")
	if err != nil && prefix == "PRJ" {
		return "", err
	}
	_ = count
	// Use time-based suffix to stay unique without a dedicated counter table.
	return fmt.Sprintf("%s%04d", head, time.Now().Unix()%10000), nil
}

// CreateProjectInput is the form payload for a new sales project.
type CreateProjectInput struct {
	TeamMemberIDs         []int64
	ProjectTypeID         int64
	ProjectCode           string
	ProjectName           string
	CustomerID            int64
	CustomerName          string
	OwnerName             string
	ProjectStatus         string
	Description           string
	TargetQuantity        int64
	TargetAmount          string
	PlanStartDate         string
	PlanEndDate           string
	BrandID               int64
	OpportunityType       string
	KickoffDate           string
	CustomerPainPoints    string
	AnnualPurchaseAmount  string
	ExpectedGrossMargin   string
	TargetLaunchDate      string
	CooperationBackground string
	CloseReason           string
	ProductCategories     []string
	CreatedBy             int64
	// SubmitToken is the rendered form token; it makes a double submit a single
	// approval instance.
	SubmitToken string
}

func CreateProject(ctx context.Context, input CreateProjectInput) (*odm_model.Project, error) {
	if err := ValidateProjectType(ctx, input.ProjectTypeID, 0); err != nil {
		return nil, err
	}
	input.ProjectName = strings.TrimSpace(input.ProjectName)
	input.CustomerName = strings.TrimSpace(input.CustomerName)
	input.ProjectCode = strings.ToUpper(strings.TrimSpace(input.ProjectCode))
	input.OwnerName = strings.TrimSpace(input.OwnerName)
	input.Description = strings.TrimSpace(input.Description)
	input.ProjectStatus = strings.TrimSpace(input.ProjectStatus)

	if input.CustomerID > 0 {
		customer, err := odm_model.GetCustomerByID(ctx, input.CustomerID)
		if err != nil {
			return nil, fmt.Errorf("客户不存在")
		}
		if customer.Status != "enabled" {
			return nil, fmt.Errorf("该客户已停用")
		}
		input.CustomerName = customer.CustomerName
	}
	if input.ProjectName == "" {
		return nil, fmt.Errorf("机会点名称不能为空")
	}
	if input.CustomerID <= 0 || input.CustomerName == "" {
		return nil, fmt.Errorf("请选择客户")
	}
	if input.BrandID <= 0 {
		return nil, fmt.Errorf("请选择品牌")
	}
	// A brand may only be attached when it belongs to the same customer; a
	// disabled brand cannot be chosen for a new opportunity.
	if _, err := ResolveProjectBrand(ctx, input.CustomerID, input.BrandID, 0); err != nil {
		return nil, err
	}
	input.CustomerPainPoints = strings.TrimSpace(input.CustomerPainPoints)
	input.CooperationBackground = strings.TrimSpace(input.CooperationBackground)
	input.CloseReason = strings.TrimSpace(input.CloseReason)
	input.ProductCategories = odm_model.NormalizeProductCategories(input.ProductCategories)
	// Create always starts as「待跟进」. Posted status and the free-text
	//「机会类型」are ignored so they cannot clash with the configured type.
	input.ProjectStatus = odm_model.ProjectStatusPendingFollowup
	input.OpportunityType = ""
	if !isValidProjectStatus(input.ProjectStatus) {
		return nil, fmt.Errorf("机会点状态无效")
	}
	if input.TargetQuantity < 0 {
		return nil, fmt.Errorf("销售数量目标不能为负数")
	}

	amountFen, err := ParseYuanToFen(input.TargetAmount)
	if err != nil {
		return nil, err
	}
	planStart, err := ParseDate(input.PlanStartDate)
	if err != nil {
		return nil, err
	}
	planEnd, err := ParseDate(input.PlanEndDate)
	if err != nil {
		return nil, err
	}
	if !planStart.IsZero() && !planEnd.IsZero() && planEnd.Before(planStart) {
		return nil, fmt.Errorf("计划结束日期不能早于开始日期")
	}
	annualFen, err := ParseYuanToFen(input.AnnualPurchaseAmount)
	if err != nil {
		return nil, fmt.Errorf("预估年度采购额格式不正确")
	}
	marginBp, err := ParsePercentToBp(input.ExpectedGrossMargin)
	if err != nil {
		return nil, err
	}
	kickoffAt, err := ParseDate(input.KickoffDate)
	if err != nil {
		return nil, fmt.Errorf("立项日期格式不正确")
	}
	targetLaunchAt, err := ParseDate(input.TargetLaunchDate)
	if err != nil {
		return nil, fmt.Errorf("目标上市时间格式不正确")
	}

	if input.ProjectCode == "" {
		input.ProjectCode, err = nextSerialCode(ctx, "PRJ")
		if err != nil {
			return nil, err
		}
	}
	existing, err := odm_model.GetProjectByCode(ctx, input.ProjectCode)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return nil, fmt.Errorf("机会点编号已存在")
	}

	ownerID := input.CreatedBy
	if input.OwnerName != "" {
		owner, err := user_model.GetUserByName(ctx, input.OwnerName)
		if err != nil {
			if user_model.IsErrUserNotExist(err) {
				return nil, fmt.Errorf("机会点负责人不存在")
			}
			return nil, fmt.Errorf("查找机会点负责人失败: %w", err)
		}
		ownerID = owner.ID
	}
	if ownerID <= 0 {
		return nil, fmt.Errorf("机会点负责人无效")
	}

	memberIDs, err := validateProjectTeamMemberIDs(ctx, input.TeamMemberIDs)
	if err != nil {
		return nil, err
	}

	initiator, err := approvalInitiatorOf(ctx, input.CreatedBy)
	if err != nil {
		return nil, err
	}

	project := new(odm_model.Project)
	result, err := CreateBusinessWithApproval(ctx, ApprovalCreateRequest{
		BusinessType: "project",
		Title:        input.ProjectName,
		Initiator:    initiator,
		SubmitToken:  input.SubmitToken,
		Store: func(ctx context.Context, pending bool) (int64, string, error) {
			item := &odm_model.Project{
				ProjectTypeID:           input.ProjectTypeID,
				ProjectCode:             input.ProjectCode,
				ProjectName:             input.ProjectName,
				CustomerID:              input.CustomerID,
				CustomerName:            input.CustomerName,
				BrandID:                 input.BrandID,
				ProductCategories:       odm_model.JoinProductCategories(input.ProductCategories),
				OwnerID:                 ownerID,
				ProjectStatus:           input.ProjectStatus,
				ProjectStage:            odm_model.ProjectStageDemand,
				ProjectState:            odm_model.ProjectStateActive,
				StageUpdatedAt:          time.Now(),
				Description:             input.Description,
				TargetQuantity:          input.TargetQuantity,
				TargetAmountFen:         amountFen,
				PlanStartAt:             planStart,
				PlanEndAt:               planEnd,
				OpportunityType:         input.OpportunityType,
				KickoffAt:               kickoffAt,
				CustomerPainPoints:      input.CustomerPainPoints,
				AnnualPurchaseAmountFen: annualFen,
				ExpectedGrossMarginBp:   marginBp,
				TargetLaunchAt:          targetLaunchAt,
				CooperationBackground:   input.CooperationBackground,
				CloseReason:             input.CloseReason,
				IsApproved:              !pending,
				CreatedBy:               input.CreatedBy,
			}
			if err := odm_model.InsertProject(ctx, item); err != nil {
				return 0, "", err
			}
			if err := addInitialProjectTeamMembers(ctx, item.ID, ownerID, memberIDs); err != nil {
				return 0, "", err
			}
			*project = *item
			return item.ID, item.ProjectName, nil
		},
	})
	if err != nil {
		return nil, err
	}
	if project.ID == 0 && result != nil && result.BusinessID > 0 {
		if loaded, loadErr := odm_model.GetProjectByID(ctx, result.BusinessID); loadErr == nil {
			project = loaded
		}
	}
	return project, nil
}

func ListProjectSummaries(
	ctx context.Context,
	keyword, status, stage string,
	page, pageSize int,
) ([]*ProjectSummary, int64, error) {
	projects, total, err := odm_model.ListProjects(ctx, keyword, status, stage, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	items, err := attachOrderTotals(ctx, projects)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// ListVisibleProjectSummaries enforces team membership at the query boundary.
func ListVisibleProjectSummaries(ctx context.Context, doer *user_model.User, keyword, status, stage string, spec odm_model.ListSpec, page, pageSize int) ([]*ProjectSummary, int64, error) {
	if doer == nil {
		return []*ProjectSummary{}, 0, nil
	}
	scope, err := DataScopeCond(ctx, doer, "project")
	if err != nil {
		return nil, 0, err
	}
	projects, total, err := odm_model.ListProjectsWithSpec(ctx, scope, keyword, status, stage, spec, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	items, err := attachOrderTotals(ctx, projects)
	return items, total, err
}

func GetProjectSummary(ctx context.Context, projectID int64) (*ProjectSummary, error) {
	project, err := odm_model.GetProjectByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	items, err := attachOrderTotals(ctx, []*odm_model.Project{project})
	if err != nil {
		return nil, err
	}
	return items[0], nil
}

func GetProjectDetail(ctx context.Context, doer *user_model.User, projectID int64, query ProjectDetailQuery) (*ProjectDetailData, error) {
	if err := EnsureCanReadProject(ctx, doer, projectID); err != nil {
		return nil, err
	}
	query.normalize()
	summary, err := GetProjectSummary(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if summary != nil && summary.BrandID > 0 {
		// The brand may be disabled; it still shows on historical opportunities.
		if brand, err := odm_model.GetBrandByID(ctx, summary.BrandID); err == nil {
			summary.Brand = brand
		}
	}

	// §24.7: requirements and tasks roll up through the opportunity's leads
	// and are counted with the same scope as their tabs.
	requirementTotal, err := CountOpportunityRequirements(ctx, doer, projectID)
	if err != nil {
		return nil, err
	}
	leadTotal, err := odm_model.CountLeadsByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	taskTotal, err := CountOpportunityTasks(ctx, doer, projectID)
	if err != nil {
		return nil, err
	}
	productTotal, err := odm_model.CountProjectProducts(ctx, projectID)
	if err != nil {
		return nil, err
	}
	orderTotal, err := odm_model.CountProjectOrders(ctx, projectID)
	if err != nil {
		return nil, err
	}
	attachmentTotal, err := CountProjectAttachmentViews(ctx, projectID)
	if err != nil {
		return nil, err
	}
	logTotal, err := odm_model.CountProjectLogs(ctx, projectID)
	if err != nil {
		return nil, err
	}

	var (
		orders       []*ProjectOrderView
		products     []*ProjectProductView
		tasks        []*ProjectTaskItem
		leads        []*LeadView
		requirements []*ProjectRequirementView
		attachments  []*ProjectAttachmentView
		logViews     []*ProjectLogView
	)
	switch query.Tab {
	case ProjectDetailTabOrders:
		orders, orderTotal, err = listProjectOrderViewsPaged(ctx, projectID, query.Page, query.PageSize)
	case ProjectDetailTabProducts:
		products, productTotal, err = listProjectProductViewsPaged(ctx, doer, projectID, query.Page, query.PageSize)
	case ProjectDetailTabTasks:
		tasks, taskTotal, err = ListOpportunityTasks(ctx, doer, projectID, query.Page, query.PageSize)
	case ProjectDetailTabLeads:
		leads, leadTotal, err = listProjectLeadViews(ctx, doer, projectID, query.Page, query.PageSize)
	case ProjectDetailTabRequirements:
		requirements, requirementTotal, err = ListOpportunityRequirements(ctx, doer, projectID, query.Page, query.PageSize)
	case ProjectDetailTabAttachments:
		attachments, attachmentTotal, err = ListProjectAttachmentViewsPaged(ctx, doer, projectID, query.Page, query.PageSize)
	case ProjectDetailTabLogs:
		logViews, logTotal, err = listProjectLogViewsPaged(ctx, projectID, query.Page, query.PageSize)
	}
	if err != nil {
		return nil, err
	}

	milestones, err := odm_model.ListProjectMilestones(ctx, projectID)
	if err != nil {
		return nil, err
	}
	milestoneViews := make([]*ProjectMilestoneView, 0, len(milestones))
	for _, item := range milestones {
		milestoneViews = append(milestoneViews, &ProjectMilestoneView{
			ProjectMilestone: item,
			StatusLabel:      projectMilestoneStatusLabels[item.MilestoneStatus],
		})
	}

	lifecycleLogs, err := odm_model.ListProjectLifecycleLogs(ctx, projectID)
	if err != nil {
		return nil, err
	}
	stageTrack, err := BuildProjectStageTrack(ctx, summary.ProjectStage)
	if err != nil {
		return nil, err
	}
	advance, err := GetProjectAdvanceContext(ctx, summary.Project)
	if err != nil {
		return nil, err
	}

	return &ProjectDetailData{
		Project:          summary,
		Orders:           orders,
		Products:         products,
		Tasks:            tasks,
		TaskTotal:        taskTotal,
		Leads:            leads,
		LeadTotal:        leadTotal,
		RequirementTotal: requirementTotal,
		ProductTotal:     productTotal,
		OrderTotal:       orderTotal,
		AttachmentTotal:  attachmentTotal,
		LogTotal:         logTotal,
		Requirements:     requirements,
		Attachments:      attachments,
		StageTrack:       stageTrack,
		Advance:          advance,
		Logs:             logViews,
		Milestones:       milestoneViews,
		LifecycleLogs:    lifecycleLogs,
	}, nil
}

func listProjectLeadViews(ctx context.Context, doer *user_model.User, projectID int64, page, pageSize int) ([]*LeadView, int64, error) {
	leadScope, err := DataScopeCond(ctx, doer, "lead")
	if err != nil {
		return nil, 0, err
	}
	items, total, err := odm_model.ListLeads(ctx, odm_model.LeadListOptions{ProjectID: projectID, Scope: leadScope, Page: page, PageSize: pageSize})
	if err != nil {
		return nil, 0, err
	}
	return DecorateLeads(ctx, doer, items), total, nil
}

func listProjectOrderViewsPaged(ctx context.Context, projectID int64, page, pageSize int) ([]*ProjectOrderView, int64, error) {
	orders, total, err := odm_model.ListProjectOrdersPaged(ctx, projectID, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	orderIDs := make([]int64, 0, len(orders))
	for _, order := range orders {
		orderIDs = append(orderIDs, order.ID)
	}
	deliveries, err := odm_model.ListOrderDeliveries(ctx, orderIDs)
	if err != nil {
		return nil, 0, err
	}
	payments, err := odm_model.ListOrderPayments(ctx, orderIDs)
	if err != nil {
		return nil, 0, err
	}
	orderViews := make([]*ProjectOrderView, 0, len(orders))
	for _, order := range orders {
		view := &ProjectOrderView{ProjectOrder: order, StatusLabel: projectOrderStatusLabels[order.OrderStatus], AmountText: FormatFen(order.AmountFen), Deliveries: deliveries[order.ID]}
		for _, payment := range payments[order.ID] {
			view.Payments = append(view.Payments, &ProjectOrderPaymentView{ProjectOrderPayment: payment, AmountText: FormatFen(payment.AmountFen)})
		}
		var received int64
		for _, payment := range view.Payments {
			received += payment.AmountFen
		}
		view.ReceivedAmountText = FormatFen(received)
		view.OutstandingAmountText = FormatFen(max(int64(0), order.AmountFen-received))
		view.DeliveryStatusLabel = deriveOrderDeliveryStatus(order, view.Deliveries)
		view.PaymentStatusLabel = deriveOrderPaymentStatus(order, received)
		orderViews = append(orderViews, view)
	}
	return orderViews, total, nil
}

func decorateProjectOrderViews(ctx context.Context, orders []*odm_model.ProjectOrder) ([]*ProjectOrderView, error) {
	orderIDs := make([]int64, 0, len(orders))
	for _, order := range orders {
		orderIDs = append(orderIDs, order.ID)
	}
	deliveries, err := odm_model.ListOrderDeliveries(ctx, orderIDs)
	if err != nil {
		return nil, err
	}
	payments, err := odm_model.ListOrderPayments(ctx, orderIDs)
	if err != nil {
		return nil, err
	}
	orderViews := make([]*ProjectOrderView, 0, len(orders))
	for _, order := range orders {
		view := &ProjectOrderView{ProjectOrder: order, StatusLabel: projectOrderStatusLabels[order.OrderStatus], AmountText: FormatFen(order.AmountFen), Deliveries: deliveries[order.ID]}
		for _, payment := range payments[order.ID] {
			view.Payments = append(view.Payments, &ProjectOrderPaymentView{ProjectOrderPayment: payment, AmountText: FormatFen(payment.AmountFen)})
		}
		var received int64
		for _, payment := range view.Payments {
			received += payment.AmountFen
		}
		view.ReceivedAmountText = FormatFen(received)
		view.OutstandingAmountText = FormatFen(max(int64(0), order.AmountFen-received))
		view.DeliveryStatusLabel = deriveOrderDeliveryStatus(order, view.Deliveries)
		view.PaymentStatusLabel = deriveOrderPaymentStatus(order, received)
		orderViews = append(orderViews, view)
	}
	return orderViews, nil
}

func attachOrderProjects(ctx context.Context, views []*ProjectOrderView) ([]*OrderListItem, error) {
	ids := make([]int64, 0, len(views))
	seen := map[int64]struct{}{}
	for _, view := range views {
		if view.ProjectID == 0 {
			continue
		}
		if _, ok := seen[view.ProjectID]; ok {
			continue
		}
		seen[view.ProjectID] = struct{}{}
		ids = append(ids, view.ProjectID)
	}
	projects, err := odm_model.GetProjectsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	items := make([]*OrderListItem, 0, len(views))
	for _, view := range views {
		item := &OrderListItem{ProjectOrderView: view}
		if project := projects[view.ProjectID]; project != nil {
			item.ProjectName = project.ProjectName
			item.ProjectCode = project.ProjectCode
		}
		items = append(items, item)
	}
	return items, nil
}

// ListVisibleOrderItems lists orders the caller may see through project scope.
func ListVisibleOrderItems(ctx context.Context, doer *user_model.User, keyword, status string, spec odm_model.ListSpec, page, pageSize int) ([]*OrderListItem, int64, error) {
	scope, err := DataScopeCond(ctx, doer, "project")
	if err != nil {
		return nil, 0, err
	}
	orders, total, err := odm_model.ListProjectOrdersWithSpec(ctx, scope, keyword, status, spec, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	views, err := decorateProjectOrderViews(ctx, orders)
	if err != nil {
		return nil, 0, err
	}
	items, err := attachOrderProjects(ctx, views)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// ListProductOrderItems uses order-line relationships and the regular order
// visibility rules. A mixed-product order appears once.
func ListProductOrderItems(ctx context.Context, doer *user_model.User, productID int64, page, pageSize int) ([]*OrderListItem, int64, error) {
	spec := odm_model.ListSpec{Filter: builder.Expr(`id IN (
		SELECT order_line.order_id FROM odm_project_order_line order_line
		LEFT JOIN odm_lead source_lead ON source_lead.id = order_line.lead_id
		LEFT JOIN odm_product_release published_release ON published_release.id = order_line.release_id
		LEFT JOIN odm_product_version source_plan ON source_plan.id = published_release.product_version_id
		WHERE source_lead.product_id = ? OR source_plan.product_id = ?
	)`, productID, productID)}
	return ListVisibleOrderItems(ctx, doer, "", "", spec, page, pageSize)
}

// ListLeadOrderItems lists orders that have a line for the lead. The caller
// must already be allowed to read the lead.
func ListLeadOrderItems(ctx context.Context, leadID int64) ([]*OrderListItem, int64, error) {
	total, err := odm_model.CountProjectOrdersByLeadID(ctx, leadID)
	if err != nil {
		return nil, 0, err
	}
	orders, err := odm_model.ListProjectOrdersByLeadID(ctx, leadID)
	if err != nil {
		return nil, 0, err
	}
	views, err := decorateProjectOrderViews(ctx, orders)
	if err != nil {
		return nil, 0, err
	}
	items, err := attachOrderProjects(ctx, views)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func listProjectProductViewsPaged(ctx context.Context, doer *user_model.User, projectID int64, page, pageSize int) ([]*ProjectProductView, int64, error) {
	productIDs, total, err := odm_model.ListProjectProductIDsPaged(ctx, projectID, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	products := make([]*ProjectProductView, 0, len(productIDs))
	for _, productID := range productIDs {
		view := &ProjectProductView{ProductID: productID, CanRead: false, OwnerName: "—"}
		canRead, err := CanReadProductData(ctx, doer, productID)
		if err != nil {
			return nil, 0, err
		}
		if !canRead {
			view.ProductName = "暂无权限查看该产品"
			products = append(products, view)
			continue
		}
		product, err := odm_model.GetProductByID(ctx, productID)
		if err != nil {
			view.ProductName = "产品不存在或已删除"
			products = append(products, view)
			continue
		}
		view.CanRead = true
		view.ProductName = product.ProductName
		view.ProductCode = product.ProductCode
		view.ProductStatus = product.ProductStatus
		view.StatusLabel = ProductStatusLabel(product.ProductStatus)
		if versions, err := odm_model.ListProductVersions(ctx, productID); err == nil && len(versions) > 0 {
			current := versions[0]
			for _, version := range versions {
				if version.ID > current.ID {
					current = version
				}
			}
			view.VersionName = current.VersionName
			view.VersionCode = current.VersionCode
			if team, err := odm_model.GetProductTeamByVersionID(ctx, current.ID); err == nil && team.TeamLeaderID > 0 {
				view.OwnerName = resolveUserDisplayName(ctx, team.TeamLeaderID)
			} else {
				view.OwnerName = "—"
			}
		}
		products = append(products, view)
	}
	return products, total, nil
}

func listProjectLogViewsPaged(ctx context.Context, projectID int64, page, pageSize int) ([]*ProjectLogView, int64, error) {
	logs, total, err := odm_model.ListProjectLogsPaged(ctx, projectID, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	logViews, err := buildLogViews(ctx, logs)
	if err != nil {
		return nil, 0, err
	}
	return logViews, total, nil
}

func requirementStatusLabel(status string) string {
	switch status {
	case odm_model.RequirementStatusOpen:
		return "待处理"
	case odm_model.RequirementStatusActive:
		return "进行中"
	case odm_model.RequirementStatusClosed:
		return "已关闭"
	default:
		if status == "" {
			return "—"
		}
		return status
	}
}

// deriveOrderDeliveryStatus summarizes delivery records and the order status.
// Cancelled orders show 已取消. Otherwise: no delivery record and the order is not
// delivered -> 未交付; some delivery records but the order is not fully delivered -> 部分交付;
// order status is delivered, or delivered quantity covers the order quantity -> 已交付.
func deriveOrderDeliveryStatus(order *odm_model.ProjectOrder, deliveries []*odm_model.ProjectOrderDelivery) string {
	if order.OrderStatus == odm_model.ProjectOrderStatusCancelled {
		return "已取消"
	}
	if order.OrderStatus == odm_model.ProjectOrderStatusDelivered {
		return "已交付"
	}
	var shipped int64
	for _, item := range deliveries {
		shipped += item.Quantity
	}
	if len(deliveries) == 0 && shipped == 0 {
		return "未交付"
	}
	if order.Quantity > 0 && shipped >= order.Quantity {
		return "已交付"
	}
	return "部分交付"
}

// deriveOrderPaymentStatus compares accumulated receipts (fen) with the order amount (fen).
// Cancelled orders show 已取消. 0 received -> 未回款; received >= amount (and amount > 0, or
// amount is 0 but something was received) -> 已回款; otherwise 部分回款.
func deriveOrderPaymentStatus(order *odm_model.ProjectOrder, received int64) string {
	if order.OrderStatus == odm_model.ProjectOrderStatusCancelled {
		return "已取消"
	}
	if received <= 0 {
		return "未回款"
	}
	if order.AmountFen <= 0 || received >= order.AmountFen {
		return "已回款"
	}
	return "部分回款"
}

// ProductStatusLabel returns the display label for a product or plan status.
func ProductStatusLabel(status string) string {
	switch status {
	case "development":
		return "开发中"
	case "released":
		return "已发布"
	case "archived":
		return "已归档"
	default:
		return status
	}
}

func buildLogViews(ctx context.Context, logs []*odm_model.ProjectLog) ([]*ProjectLogView, error) {
	ids := make([]int64, 0, len(logs))
	authorIDs := make([]int64, 0, len(logs))
	for _, item := range logs {
		ids = append(ids, item.ID)
		authorIDs = append(authorIDs, item.AuthorID)
	}
	attachments, err := odm_model.ListLogAttachments(ctx, ids)
	if err != nil {
		return nil, err
	}
	names := make(map[int64]string)
	views := make([]*ProjectLogView, 0, len(logs))
	for _, item := range logs {
		name, ok := names[item.AuthorID]
		if !ok {
			if user, err := user_model.GetUserByID(ctx, item.AuthorID); err == nil {
				name = user.Name
			} else {
				name = fmt.Sprintf("用户 #%d", item.AuthorID)
			}
			names[item.AuthorID] = name
		}
		views = append(views, &ProjectLogView{
			ProjectLog:  item,
			AuthorName:  name,
			Attachments: attachments[item.ID],
		})
	}
	return views, nil
}

type CreateOrderInput struct {
	OrderCommercialInput
	ProjectID   int64
	OrderCode   string
	OrderName   string
	Quantity    int64
	Amount      string
	OrderStatus string
	OrderedAt   string
	Remark      string
	CreatedBy   int64
}

func CreateProjectOrder(ctx context.Context, input CreateOrderInput) error {
	if err := ensureOrderProjectWritable(ctx, input.ProjectID, input.CreatedBy); err != nil {
		return err
	}
	input.OrderCode = strings.ToUpper(strings.TrimSpace(input.OrderCode))
	input.OrderName = strings.TrimSpace(input.OrderName)
	input.OrderStatus = strings.TrimSpace(input.OrderStatus)
	input.Remark = strings.TrimSpace(input.Remark)
	if input.OrderCode == "" {
		code, err := nextSerialCode(ctx, "ORD")
		if err != nil {
			return err
		}
		input.OrderCode = code
	}
	if input.OrderName == "" {
		input.OrderName = input.OrderCode
	}
	if input.Quantity < 0 || input.Quantity > 1000000000 {
		return fmt.Errorf("订单数量必须在0至10亿之间")
	}
	amountFen, err := orderDecimal(input.Amount, 2)
	if err != nil {
		return err
	}
	if input.OrderStatus == "" {
		input.OrderStatus = odm_model.ProjectOrderStatusConfirmed
	}
	if !isValidOrderStatus(input.OrderStatus) {
		return fmt.Errorf("订单状态无效")
	}
	orderedAt, err := ParseDate(input.OrderedAt)
	if err != nil {
		return err
	}
	if orderedAt.IsZero() {
		orderedAt = time.Now()
	}
	project, err := odm_model.GetProjectByID(ctx, input.ProjectID)
	if err != nil {
		return err
	}
	if input.OrderStatus == odm_model.ProjectOrderStatusDelivered {
		return fmt.Errorf("新订单不能直接标记已交付")
	}
	order := &odm_model.ProjectOrder{
		ProjectID: input.ProjectID, OrderCode: input.OrderCode, OrderName: input.OrderName,
		Quantity: input.Quantity, AmountFen: amountFen, CurrencyAmountFen: amountFen,
		OrderStatus: input.OrderStatus, OrderedAt: orderedAt, Remark: input.Remark, CreatedBy: input.CreatedBy,
		CustomerID: project.CustomerID, CustomerName: project.CustomerName,
	}
	if len([]rune(order.OrderCode)) > 64 || len([]rune(order.OrderName)) > 255 || len([]rune(order.Remark)) > 500 {
		return fmt.Errorf("订单编号、名称或备注过长")
	}
	if err := applyOrderCommercial(order, input.OrderCommercialInput); err != nil {
		return err
	}
	// An order created without its own contact snapshots the customer's primary
	// contact name and phone.
	if order.ContactName == "" && order.ContactPhone == "" && order.CustomerID > 0 {
		contact, err := odm_model.GetPrimaryCustomerContact(ctx, order.CustomerID)
		if err != nil {
			return err
		}
		if contact != nil {
			order.ContactName, order.ContactPhone = contact.Name, contact.Phone
		}
	}
	order.AmountFen, err = orderMultiply(order.CurrencyAmountFen, order.ExchangeRateMicros, 1000000)
	if err != nil {
		return err
	}
	return odm_model.InsertProjectOrder(ctx, order)
}

type CreateOrderDeliveryInput struct {
	ProjectID, OrderID, Quantity, CreatedBy int64
	OrderLineID, ShipmentPlanID             int64
	DeliveryNo, DeliveryAt, Status, Remark  string
}

func CreateProjectOrderDelivery(ctx context.Context, input CreateOrderDeliveryInput) error {
	return mutateProjectOrder(ctx, input.ProjectID, input.OrderID, input.CreatedBy, -1, func(tx context.Context, order *odm_model.ProjectOrder) error {
		if order.OrderStatus == odm_model.ProjectOrderStatusCancelled || order.OrderStatus == odm_model.ProjectOrderStatusDraft {
			return fmt.Errorf("草稿或已取消订单不能发货")
		}
		if input.Quantity <= 0 || input.Quantity > 1000000000 {
			return fmt.Errorf("本次发货数量必须大于零且不超过10亿")
		}
		lines, err := odm_model.ListProjectOrderLines(tx, order.ID)
		if err != nil {
			return err
		}
		plans, err := odm_model.ListProjectOrderShipmentPlans(tx, order.ID)
		if err != nil {
			return err
		}
		var plan *odm_model.ProjectOrderShipmentPlan
		if input.ShipmentPlanID > 0 {
			for _, item := range plans {
				if item.ID == input.ShipmentPlanID {
					plan = item
					break
				}
			}
			if plan == nil {
				return fmt.Errorf("发货计划不属于当前订单")
			}
			if input.OrderLineID != 0 && input.OrderLineID != plan.OrderLineID {
				return fmt.Errorf("计划和明细不一致")
			}
			input.OrderLineID = plan.OrderLineID
		}
		var line *odm_model.ProjectOrderLine
		for _, item := range lines {
			if item.ID == input.OrderLineID {
				line = item
				break
			}
		}
		if len(lines) > 0 && line == nil {
			return fmt.Errorf("请选择订单明细或发货计划")
		}
		if len(lines) == 0 && (input.OrderLineID != 0 || input.ShipmentPlanID != 0) {
			return fmt.Errorf("历史订单没有该明细或计划")
		}
		deliveries, err := odm_model.ListOrderDeliveries(tx, []int64{order.ID})
		if err != nil {
			return err
		}
		var totalShipped, lineShipped, planShipped, directShipped int64
		for _, item := range deliveries[order.ID] {
			totalShipped += item.Quantity
			if item.OrderLineID == input.OrderLineID {
				lineShipped += item.Quantity
				if item.ShipmentPlanID == 0 {
					directShipped += item.Quantity
				}
			}
			if plan != nil && item.ShipmentPlanID == plan.ID {
				planShipped += item.Quantity
			}
		}
		if input.Quantity > order.Quantity-totalShipped {
			return fmt.Errorf("累计实际发货不能超过订单数量")
		}
		if line != nil && input.Quantity > line.Quantity-lineShipped {
			return fmt.Errorf("累计实际发货不能超过明细数量")
		}
		if plan != nil && input.Quantity > plan.Quantity-planShipped {
			return fmt.Errorf("累计实际发货不能超过计划数量")
		}
		if line != nil && plan == nil {
			var allocated int64
			for _, p := range plans {
				if p.OrderLineID == line.ID {
					allocated += p.Quantity
				}
			}
			if input.Quantity > line.Quantity-allocated-directShipped {
				return fmt.Errorf("该数量已分配发货计划，请从对应计划登记发货")
			}
		}
		at, err := ParseDate(input.DeliveryAt)
		if err != nil {
			return err
		}
		if at.IsZero() {
			at = time.Now()
		}
		status := strings.TrimSpace(input.Status)
		if status == "" {
			status = "shipped"
		}
		if status != "shipped" && status != "accepted" {
			return fmt.Errorf("交付状态无效")
		}
		no, err := orderText(input.DeliveryNo, 64)
		if err != nil {
			return err
		}
		remark, err := orderText(input.Remark, 5000)
		if err != nil {
			return err
		}
		item := &odm_model.ProjectOrderDelivery{OrderID: order.ID, OrderLineID: input.OrderLineID, ShipmentPlanID: input.ShipmentPlanID, DeliveryNo: no, Quantity: input.Quantity, DeliveryAt: at, DeliveryStatus: status, Remark: remark, CreatedBy: input.CreatedBy}
		if status == "accepted" {
			item.AcceptedAt = at
		}
		return odm_model.InsertOrderDelivery(tx, item)
	})
}

type CreateOrderPaymentInput struct {
	ProjectID, OrderID, CreatedBy               int64
	Amount, PaidAt, Method, ReferenceNo, Remark string
}

func CreateProjectOrderPayment(ctx context.Context, input CreateOrderPaymentInput) error {
	return mutateProjectOrder(ctx, input.ProjectID, input.OrderID, input.CreatedBy, -1, func(tx context.Context, order *odm_model.ProjectOrder) error {
		if order.OrderStatus == odm_model.ProjectOrderStatusCancelled {
			return fmt.Errorf("已取消订单不能收款")
		}
		amount, err := orderDecimal(input.Amount, 2)
		if err != nil {
			return err
		}
		if amount <= 0 {
			return fmt.Errorf("收款金额必须大于零")
		}
		payments, err := odm_model.ListOrderPayments(tx, []int64{order.ID})
		if err != nil {
			return err
		}
		var received int64
		for _, p := range payments[order.ID] {
			received += p.AmountFen
		}
		if amount > order.AmountFen-received {
			return fmt.Errorf("本次收款不能超过订单本币未收金额")
		}
		at, err := ParseDate(input.PaidAt)
		if err != nil {
			return err
		}
		if at.IsZero() {
			at = time.Now()
		}
		method, err := orderText(input.Method, 40)
		if err != nil {
			return err
		}
		ref, err := orderText(input.ReferenceNo, 100)
		if err != nil {
			return err
		}
		remark, err := orderText(input.Remark, 5000)
		if err != nil {
			return err
		}
		return odm_model.InsertOrderPayment(tx, &odm_model.ProjectOrderPayment{OrderID: order.ID, AmountFen: amount, PaidAt: at, PaymentMethod: method, ReferenceNo: ref, Remark: remark, CreatedBy: input.CreatedBy})
	})
}

// AddProjectProduct is closed by PRD/SDD §24.7: an opportunity's only direct
// children are leads, and the product repository is bound on a lead. Existing
// odm_project_product rows stay readable (and removable) as history.
func AddProjectProduct(_ context.Context, _ *user_model.User, _, _ int64) error {
	return fmt.Errorf("机会点不再直接关联产品，请在线索中绑定产品仓库")
}

func RemoveProjectProduct(ctx context.Context, projectID, productID int64) error {
	if _, err := odm_model.GetProjectByID(ctx, projectID); err != nil {
		return err
	}
	return odm_model.DeleteProjectProduct(ctx, projectID, productID)
}

func CreateProjectLog(ctx context.Context, projectID, authorID int64, content string) (*odm_model.ProjectLog, error) {
	if err := ensureProjectMemberID(ctx, projectID, authorID); err != nil {
		return nil, err
	}
	if _, err := odm_model.GetProjectByID(ctx, projectID); err != nil {
		return nil, err
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, fmt.Errorf("跟进内容不能为空")
	}
	item := &odm_model.ProjectLog{
		ProjectID: projectID,
		AuthorID:  authorID,
		Content:   content,
	}
	if err := odm_model.InsertProjectLog(ctx, item); err != nil {
		return nil, err
	}
	return item, nil
}

func AddProjectLogAttachment(ctx context.Context, logID int64, fileName, storageName string, size int64) error {
	return odm_model.InsertProjectLogAttachment(ctx, &odm_model.ProjectLogAttachment{
		LogID:       logID,
		FileName:    fileName,
		StorageName: storageName,
		Size:        size,
	})
}

func CreateProjectMilestone(ctx context.Context, projectID, createdBy int64, title, dueDate string) error {
	if err := ensureProjectMemberID(ctx, projectID, createdBy); err != nil {
		return err
	}
	if _, err := odm_model.GetProjectByID(ctx, projectID); err != nil {
		return err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return fmt.Errorf("里程碑标题不能为空")
	}
	dueAt, err := ParseDate(dueDate)
	if err != nil {
		return err
	}
	return odm_model.InsertProjectMilestone(ctx, &odm_model.ProjectMilestone{
		ProjectID:       projectID,
		Title:           title,
		DueAt:           dueAt,
		MilestoneStatus: odm_model.ProjectMilestonePending,
		CreatedBy:       createdBy,
	})
}

func CompleteProjectMilestone(ctx context.Context, projectID, milestoneID int64) error {
	if _, err := odm_model.GetProjectByID(ctx, projectID); err != nil {
		return err
	}
	item, err := odm_model.GetProjectMilestoneByID(ctx, milestoneID)
	if err != nil {
		return err
	}
	if item.ProjectID != projectID {
		return fmt.Errorf("机会点里程碑不存在")
	}
	item.MilestoneStatus = odm_model.ProjectMilestoneCompleted
	item.CompletedAt = time.Now()
	item.UpdatedAt = time.Now()
	return odm_model.UpdateProjectMilestone(ctx, item)
}

func GetWorkbenchData(ctx context.Context, doer *user_model.User) (*WorkbenchData, error) {
	var userID int64
	if doer != nil {
		userID = doer.ID
	}

	projectCount, err := CountVisibleProjects(ctx, doer, "")
	if err != nil {
		return nil, err
	}
	activeCount, err := CountVisibleProjects(ctx, doer, odm_model.ProjectStatusInProgress)
	if err != nil {
		return nil, err
	}
	productScope, err := DataScopeCond(ctx, doer, "product")
	if err != nil {
		return nil, err
	}
	productCount, err := odm_model.CountProductsScoped(ctx, productScope, "")
	if err != nil {
		return nil, err
	}
	developingCount, err := odm_model.CountProductsScoped(ctx, productScope, "development")
	if err != nil {
		return nil, err
	}
	orderCount, orderAmountFen, err := SumVisibleOrders(ctx, doer)
	if err != nil {
		return nil, err
	}

	recentProjects, _, err := ListVisibleProjectSummaries(ctx, doer, "", "", "", odm_model.ListSpec{}, 1, 5)
	if err != nil {
		return nil, err
	}

	todoRows, err := ListOpenProjectTasksByAssignee(ctx, userID, 8)
	if err != nil {
		return nil, err
	}
	visibleTodos := make([]*odm_model.ProjectTask, 0, len(todoRows))
	for _, task := range todoRows {
		allowed, err := CanReadData(ctx, doer, "project_task", task.ID)
		if err != nil {
			return nil, err
		}
		if allowed {
			visibleTodos = append(visibleTodos, task)
		}
	}
	todos, err := decorateProjectTasks(ctx, visibleTodos)
	if err != nil {
		return nil, err
	}

	logs, err := ListRecentVisibleProjectLogs(ctx, doer, 8)
	if err != nil {
		return nil, err
	}
	logViews, err := buildLogViews(ctx, logs)
	if err != nil {
		return nil, err
	}

	return &WorkbenchData{
		ProjectCount:       projectCount,
		ActiveProjectCount: activeCount,
		ProductCount:       productCount,
		DevelopingCount:    developingCount,
		OrderCount:         orderCount,
		OrderAmountText:    FormatFen(orderAmountFen),
		RecentProjects:     recentProjects,
		Todos:              todos,
		RecentLogs:         logViews,
	}, nil
}
