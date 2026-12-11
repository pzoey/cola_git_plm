// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// T34 lead review. Submitting a lead draft writes the lead and its initial
// work items (all unapproved) and starts one code-generated approval
// instance of the generic engine: step 1 「团队确认」 (acknowledge, every
// person of the opportunity team), step 2 「负责人审批」 (approve, the
// opportunity owner). There is no flow definition and no separate review
// table.

const (
	leadReviewStepAcknowledge = "团队确认"
	leadReviewStepApprove     = "负责人审批"
)

// LeadReviewSubmitResult is the outcome of a submitted draft.
type LeadReviewSubmitResult struct {
	LeadID     int64
	InstanceID int64
}

// leadReviewRoster is the frozen team of one submission.
type leadReviewRoster struct {
	Members []ApprovalAssignee
	Owner   ApprovalAssignee
}

// buildLeadReviewRoster reads the opportunity team and refuses people who
// cannot act; nobody is skipped automatically.
func buildLeadReviewRoster(ctx context.Context, project *odm_model.Project) (*leadReviewRoster, error) {
	if project == nil || project.OwnerID <= 0 {
		return nil, errors.New("机会点没有有效负责人，不能提交线索评审")
	}
	people, err := ListProjectTeamPeople(ctx, project, false)
	if err != nil {
		return nil, err
	}
	roster := &leadReviewRoster{}
	blocked := make([]string, 0)
	seen := map[int64]bool{}
	for _, person := range people {
		if seen[person.ID] {
			continue
		}
		seen[person.ID] = true
		if !person.Available {
			label := person.Name
			if person.IsOwner {
				label += "（负责人）"
			}
			blocked = append(blocked, label)
			continue
		}
		assignee := ApprovalAssignee{UserID: person.ID, UserName: person.Name}
		roster.Members = append(roster.Members, assignee)
		if person.IsOwner {
			roster.Owner = assignee
		}
	}
	if len(blocked) > 0 {
		return nil, fmt.Errorf("以下人员当前无法办理线索评审，请先调整机会点团队后再提交：%s", strings.Join(blocked, "、"))
	}
	if roster.Owner.UserID <= 0 {
		return nil, errors.New("机会点没有有效负责人，不能提交线索评审")
	}
	return roster, nil
}

func (r *leadReviewRoster) steps() []ApprovalStepSnapshot {
	return []ApprovalStepSnapshot{
		{StepIndex: 1, StepName: leadReviewStepAcknowledge, Kind: odm_model.ApprovalStepKindAcknowledge, Assignees: append([]ApprovalAssignee(nil), r.Members...)},
		{StepIndex: 2, StepName: leadReviewStepApprove, Kind: odm_model.ApprovalStepKindApprove, Assignees: []ApprovalAssignee{r.Owner}},
	}
}

// SubmitLeadDraft submits the user's draft for lead review. The draft must
// still be at expectedVersion. Everything is written in one transaction.
func SubmitLeadDraft(ctx context.Context, doer *user_model.User, draftID int64, expectedVersion int) (*LeadReviewSubmitResult, error) {
	if err := requireApprovalActor(doer); err != nil {
		return nil, err
	}
	view, err := GetLeadDraftForUser(ctx, doer, draftID)
	if err != nil {
		return nil, err
	}
	draft, payload := view.Draft, view.Payload
	if draft.Status != odm_model.LeadDraftStatusDraft {
		return nil, errors.New("该草稿已提交线索评审或已通过，不能重复提交")
	}
	if draft.Version != expectedVersion {
		return nil, odm_model.ErrLeadDraftVersionConflict
	}
	project, err := ensureLeadDraftProject(ctx, doer, draft.ProjectID)
	if err != nil {
		return nil, err
	}
	if !project.IsApproved {
		return nil, errors.New("所属机会点尚未生效，不能提交线索评审")
	}
	if issues := ValidateLeadDraft(ctx, project, payload); len(issues) > 0 {
		msgs := make([]string, 0, len(issues))
		for _, issue := range issues {
			msgs = append(msgs, issue.Message)
		}
		return nil, errors.New(strings.Join(msgs, "；"))
	}
	roster, err := buildLeadReviewRoster(ctx, project)
	if err != nil {
		return nil, err
	}
	initiator, err := approvalInitiatorOf(ctx, doer.ID)
	if err != nil {
		return nil, err
	}
	launchAt, err := optionalLeadDate(payload.CustomerTargetLaunchDate, "客户目标上市日期")
	if err != nil {
		return nil, err
	}
	closeAt, err := optionalLeadDate(payload.ExpectedCloseAt, "预计成交时间")
	if err != nil {
		return nil, err
	}
	amountFen, err := ParseYuanToFen(payload.ExpectedAmount)
	if err != nil {
		return nil, err
	}

	result := &LeadReviewSubmitResult{}
	err = db.WithTx(ctx, func(ctx context.Context) error {
		lead, parentID, err := storeLeadReviewLead(ctx, initiator, draft, project, payload, launchAt, closeAt, amountFen)
		if err != nil {
			return err
		}
		result.LeadID = lead.ID
		instance, err := createApprovalInstance(ctx, createApprovalInstanceArgs{
			businessType:     "lead",
			businessID:       lead.ID,
			businessTitle:    lead.Name,
			initiator:        initiator,
			traceID:          NewApprovalTraceID(),
			submitKey:        fmt.Sprintf("lead_review:draft:%d:v%d", draft.ID, draft.Version),
			parentInstanceID: parentID,
			steps:            roster.steps(),
			flowKind:         odm_model.ApprovalFlowKindLeadReview,
		})
		if err != nil {
			return err
		}
		result.InstanceID = instance.ID
		trusted := withLeadReviewTrusted(ctx, lead.ID, instance.ID)
		// The initial work items are written after the instance, so the
		// internal reads of the unapproved lead see this submission.
		for _, item := range payload.Items {
			if _, err := createLeadReviewRequirement(trusted, initiator, lead, item, instance.ID); err != nil {
				return fmt.Errorf("工作事项「%s」：%w", leadDraftItemLabel(item), err)
			}
		}
		if err := captureApprovalBusinessSnapshot(ctx, instance); err != nil {
			return err
		}
		return odm_model.MarkLeadDraftSubmitted(ctx, draft.ID, draft.Version, lead.ID)
	})
	if err != nil {
		return nil, err
	}
	notifyApprovalPending(ctx, result.InstanceID)
	KickBusinessEventDispatch()
	return result, nil
}

func optionalLeadDate(value, label string) (*time.Time, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	parsed, err := ParseDate(value)
	if err != nil {
		return nil, fmt.Errorf("%s格式不正确，请使用 YYYY-MM-DD", label)
	}
	return &parsed, nil
}

// storeLeadReviewLead writes the unapproved lead of the draft: a new lead on
// the first submit, the same lead on a resubmit after return or withdraw. It
// returns the previous round of a resubmitted lead.
func storeLeadReviewLead(ctx context.Context, initiator *user_model.User, draft *odm_model.LeadDraft, project *odm_model.Project, p *LeadDraftPayload, launchAt, closeAt *time.Time, amountFen int64) (*odm_model.Lead, int64, error) {
	if draft.LeadID <= 0 {
		lead := &odm_model.Lead{
			LeadCode: fmt.Sprintf("LEAD-%d", time.Now().UnixNano()),
			Name:     p.Name, CustomerID: project.CustomerID, ProjectID: project.ID, BrandID: project.BrandID,
			ProductCategory: p.ProductCategory, OwnerID: p.OwnerID, Status: odm_model.LeadStatusOpen,
			ExpectedAmountFen: amountFen, ExpectedCloseAt: closeAt,
			IsApproved: false, CreatedBy: initiator.ID,
		}
		applyLeadReviewDemand(lead, p, launchAt)
		if _, err := db.GetEngine(ctx).Insert(lead); err != nil {
			return nil, 0, fmt.Errorf("创建线索失败：%w", err)
		}
		return lead, 0, nil
	}
	lead, err := odm_model.GetLeadByID(ctx, draft.LeadID)
	if err != nil {
		return nil, 0, err
	}
	if lead.IsApproved {
		return nil, 0, errors.New("该线索已生效，不能再次提交线索评审")
	}
	if lead.ProjectID != project.ID {
		return nil, 0, errors.New("重新提交不能更换所属机会点")
	}
	if pending, err := odm_model.GetPendingApprovalInstanceByBusiness(ctx, "lead", lead.ID); err != nil {
		return nil, 0, err
	} else if pending != nil {
		return nil, 0, errors.New("该线索已在评审中，请等待评审结果")
	}
	parent, err := odm_model.GetLatestApprovalInstanceByBusiness(ctx, "lead", lead.ID)
	if err != nil {
		return nil, 0, err
	}
	var parentID int64
	if parent != nil {
		if parent.InitiatedBy != initiator.ID {
			return nil, 0, errors.New("只有原提交人可以重新提交线索评审")
		}
		parentID = parent.ID
	}
	lead.Name, lead.ProductCategory, lead.OwnerID = p.Name, p.ProductCategory, p.OwnerID
	lead.CustomerID, lead.BrandID = project.CustomerID, project.BrandID
	lead.ExpectedAmountFen, lead.ExpectedCloseAt = amountFen, closeAt
	applyLeadReviewDemand(lead, p, launchAt)
	if _, err := db.GetEngine(ctx).ID(lead.ID).Cols(
		"name", "product_category", "owner_id", "customer_id", "brand_id", "expected_amount_fen", "expected_close_at",
		"target_market", "usage_scenario", "customer_demand", "customer_target_launch_date", "customer_constraints",
		"reference_note", "target_price_note", "quantity_note",
	).Update(lead); err != nil {
		return nil, 0, fmt.Errorf("更新线索失败：%w", err)
	}
	return lead, parentID, nil
}

func applyLeadReviewDemand(lead *odm_model.Lead, p *LeadDraftPayload, launchAt *time.Time) {
	lead.TargetMarket, lead.UsageScenario = p.TargetMarket, p.UsageScenario
	lead.CustomerDemand, lead.CustomerTargetLaunchDate = p.CustomerDemand, launchAt
	lead.CustomerConstraints, lead.ReferenceNote = p.CustomerConstraints, p.ReferenceNote
	lead.TargetPriceNote, lead.QuantityNote = p.TargetPriceNote, p.QuantityNote
}

// createLeadReviewRequirement writes one unapproved initial work item of a
// lead review round with the work item rules of CreateRequirement (category,
// schema version, template initiation fields, action items), without its own
// approval flow and without the lead stage check: the lead review sheet
// covers it. CreateRequirement is not changed.
func createLeadReviewRequirement(ctx context.Context, initiator *user_model.User, lead *odm_model.Lead, item *LeadDraftItem, instanceID int64) (*odm_model.ProjectRequirement, error) {
	input := item.RequirementInput(initiator.ID)
	input.CustomerID, input.ProjectID, input.LeadID = lead.CustomerID, lead.ProjectID, lead.ID
	if err := normalizeRequirementDescription(&input); err != nil {
		return nil, err
	}
	if _, err := resolveNewRequirementCategory(ctx, &input); err != nil {
		return nil, err
	}
	if err := validateRequirementInput(ctx, input, 0, 0); err != nil {
		return nil, err
	}
	priority, expectedAt, err := normalizeRequirementCommon(input, "")
	if err != nil {
		return nil, err
	}
	schemaDoc, schemaVersion, err := activeRequirementSchema(ctx, input.RequirementTypeID)
	if err != nil {
		return nil, err
	}
	fill := &SchemaFillContext{Doer: initiator, Lead: lead, Requirement: &odm_model.ProjectRequirement{
		CustomerID: input.CustomerID, ProjectID: input.ProjectID,
		Title: input.Title, OwnerID: input.OwnerID, CreatedBy: input.CreatedBy,
	}}
	usedTemplate, err := odm_model.GetActiveRequirementProcessTemplate(ctx, input.RequirementTypeID)
	if err != nil {
		return nil, err
	}
	initiation, err := requirementTemplateInitiation(usedTemplate, schemaVersion)
	if err != nil {
		return nil, err
	}
	var extJSON string
	if initiation != nil {
		if input.Process != nil && input.Process.TemplateID > 0 && input.Process.TemplateID != usedTemplate.ID {
			return nil, errors.New("该工作事项分类的任务模板已更新，请重新编辑该事项后再提交")
		}
		extJSON, err = buildRequirementInitiationExt(ctx, fill, schemaDoc, initiation, input.RequirementTypeID, input)
	} else {
		extJSON, err = buildRequirementExt(ctx, fill, schemaDoc, input.RequirementTypeID, input)
	}
	if err != nil {
		return nil, err
	}
	requirement := &odm_model.ProjectRequirement{
		RequirementCode: fmt.Sprintf("REQ-%d", time.Now().UnixNano()),
		CustomerID:      input.CustomerID, ProjectID: input.ProjectID,
		Title: input.Title, Description: strings.TrimSpace(input.Description), DescriptionFormat: input.DescriptionFormat,
		ExpectedResult: strings.TrimSpace(input.ExpectedResult), AcceptanceCriteria: strings.TrimSpace(input.AcceptanceCriteria),
		RequirementType: input.RequirementType, RequirementTypeID: input.RequirementTypeID,
		SchemaVersion: schemaVersion, ExtJSON: extJSON, Nature: odm_model.RequirementNatureNew,
		Priority: priority, ExpectedCompletionAt: expectedAt,
		OwnerID: input.OwnerID, Status: odm_model.RequirementStatusOpen,
		InternalReviewStatus: "not_started", CustomerConfirmStatus: "unconfirmed",
		SourceType: odm_model.RequirementSourceManual,
		IsApproved: false, CreatedBy: input.CreatedBy, LeadReviewInstanceID: instanceID,
	}
	if _, err := db.GetEngine(ctx).Insert(requirement); err != nil {
		return nil, fmt.Errorf("创建工作事项失败：%w", err)
	}
	if _, err := odm_model.InsertRequirementLead(ctx, requirement.ID, lead.ID, initiator.ID); err != nil {
		return nil, err
	}
	if input.Process != nil {
		if err := generateRequirementProcess(ctx, initiator, requirement, input.Process); err != nil {
			return nil, err
		}
	}
	return requirement, nil
}

// ListLeadReviewRequirements returns the initial work items of one round.
func ListLeadReviewRequirements(ctx context.Context, instanceID int64) ([]*odm_model.ProjectRequirement, error) {
	items := make([]*odm_model.ProjectRequirement, 0)
	if instanceID <= 0 {
		return items, nil
	}
	if err := db.GetEngine(ctx).Where("lead_review_instance_id = ?", instanceID).Asc("id").Find(&items); err != nil {
		return nil, fmt.Errorf("读取线索评审工作事项失败：%w", err)
	}
	return items, nil
}

// requirementLockedByLeadReview reports whether the work item belongs to a
// lead review round that is still running.
func requirementLockedByLeadReview(ctx context.Context, requirementID int64) (bool, error) {
	var instanceID int64
	has, err := db.GetEngine(ctx).Table("odm_work_item").Where("id = ?", requirementID).Cols("lead_review_instance_id").Get(&instanceID)
	if err != nil || !has || instanceID <= 0 {
		return false, err
	}
	instance, err := odm_model.GetApprovalInstanceByID(ctx, instanceID)
	if err != nil {
		return false, nil
	}
	return instance.Status == odm_model.ApprovalInstanceStatusPending, nil
}

func init() {
	registerApprovalCodeFlow(odm_model.ApprovalFlowKindLeadReview, &approvalCodeFlow{
		Label:            "线索评审",
		BuildSnapshot:    buildLeadReviewSnapshot,
		ValidateDecision: validateLeadReviewDecision,
		ResolveStep:      resolveLeadReviewStep,
		ApplyApproved:    applyLeadReviewApproved,
		Release:          releaseLeadReview,
	})
}

// buildLeadReviewSnapshot freezes the whole lead review sheet: the lead, the
// customer demand and commercial terms (as text), the frozen team and the
// initial work items of this round.
func buildLeadReviewSnapshot(ctx context.Context, instance *odm_model.ApprovalInstance) (*ApprovalSnapshot, error) {
	lead, err := odm_model.GetLeadByID(ctx, instance.BusinessID)
	if err != nil {
		return nil, err
	}
	snapshot := newApprovalSnapshot("lead", lead.ID)
	snapshot.Document.Title, snapshot.Document.Code = lead.Name, lead.LeadCode
	names := map[int64]string{}
	nameOf := func(id int64) string {
		if id <= 0 {
			return ""
		}
		if name, ok := names[id]; ok {
			return name
		}
		name := fmt.Sprintf("#%d", id)
		if u, err := user_model.GetUserByID(ctx, id); err == nil {
			name = u.DisplayName()
		}
		names[id] = name
		return name
	}
	projectName, customerName := "", ""
	if project, err := odm_model.GetProjectByID(ctx, lead.ProjectID); err == nil {
		projectName = project.ProjectName + "（" + project.ProjectCode + "）"
	}
	if customer, err := odm_model.GetCustomerByID(ctx, lead.CustomerID); err == nil {
		customerName = customer.CustomerName
		snapshot.Document.Subtitle = customerName
	}
	dateText := func(t *time.Time) string {
		if t == nil || t.IsZero() {
			return ""
		}
		return t.Format("2006-01-02")
	}
	amount := ""
	if lead.ExpectedAmountFen > 0 {
		amount = fmt.Sprintf("￥%.2f", float64(lead.ExpectedAmountFen)/100)
	}
	snapshot.addSection(&ApprovalSnapshotSection{Title: "基本信息", Fields: []*ApprovalSnapshotField{
		{Label: "线索名称", Value: lead.Name}, {Label: "所属机会点", Value: projectName},
		{Label: "客户", Value: customerName}, {Label: "线索负责人", Value: nameOf(lead.OwnerID)},
		{Label: "产品品类", Value: lead.ProductCategory}, {Label: "申请人", Value: nameOf(instance.InitiatedBy)},
	}})
	snapshot.addSection(&ApprovalSnapshotSection{Title: "客户需求", Fields: []*ApprovalSnapshotField{
		{Label: "客户需求", Value: lead.CustomerDemand, Wide: true},
		{Label: "目标市场", Value: lead.TargetMarket}, {Label: "客户目标上市日期", Value: dateText(lead.CustomerTargetLaunchDate)},
		{Label: "使用场景", Value: lead.UsageScenario, Wide: true},
		{Label: "约束条件", Value: lead.CustomerConstraints, Wide: true},
		{Label: "参考说明", Value: lead.ReferenceNote, Wide: true},
	}})
	snapshot.addSection(&ApprovalSnapshotSection{Title: "商务条款", Fields: []*ApprovalSnapshotField{
		{Label: "目标价格说明", Value: lead.TargetPriceNote, Wide: true},
		{Label: "数量说明", Value: lead.QuantityNote, Wide: true},
		{Label: "预计金额", Value: amount}, {Label: "预计成交时间", Value: dateText(lead.ExpectedCloseAt)},
	}})
	steps, err := DecodeApprovalSnapshot(instance.ApproverSnapshot)
	if err != nil {
		return nil, err
	}
	team := &ApprovalSnapshotTable{Columns: []string{"人员", "办理"}}
	for _, step := range steps {
		for _, assignee := range step.Assignees {
			role := "知悉并确认"
			if step.Kind == odm_model.ApprovalStepKindApprove {
				role = "负责人审批"
			}
			team.Rows = append(team.Rows, []string{assignee.UserName, role})
		}
	}
	snapshot.addSection(&ApprovalSnapshotSection{Title: "评审团队（提交时固化）", Table: team})
	items, err := ListLeadReviewRequirements(ctx, instance.ID)
	if err != nil {
		return nil, err
	}
	table := &ApprovalSnapshotTable{Columns: []string{"编号", "标题", "分类", "负责人", "期望完成", "计划任务"}}
	for _, item := range items {
		tasks, err := db.GetEngine(ctx).Where("work_item_id = ?", item.ID).Count(new(odm_model.ProjectTask))
		if err != nil {
			return nil, err
		}
		expected := ""
		if !item.ExpectedCompletionAt.IsZero() {
			expected = item.ExpectedCompletionAt.Format("2006-01-02")
		}
		table.Rows = append(table.Rows, []string{
			item.RequirementCode, item.Title, item.RequirementType, nameOf(item.OwnerID), expected, fmt.Sprintf("%d 项", tasks),
		})
	}
	snapshot.addSection(&ApprovalSnapshotSection{Title: "首批工作事项", Table: table})
	return snapshot, nil
}

// leadReviewUserAvailable reports whether the person can still act: an
// active, login-enabled individual account whose employment is active.
func leadReviewUserAvailable(ctx context.Context, userID int64) (bool, error) {
	user, err := user_model.GetUserByID(ctx, userID)
	if err != nil {
		if user_model.IsErrUserNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if !user.IsIndividual() || !user.IsActive || user.ProhibitLogin {
		return false, nil
	}
	org, err := getUserOrg(ctx, userID)
	if err != nil {
		return false, err
	}
	return org.EmploymentStatus == orgActive, nil
}

// leadReviewHandovers maps each person whose task of the instance was moved
// to the receiver. User transfer is closed for lead review, so every
// transfer record comes from the resignation handover.
func leadReviewHandovers(ctx context.Context, instanceID int64) (func(int64) int64, error) {
	records, err := odm_model.ListApprovalRecordsByInstance(ctx, instanceID)
	if err != nil {
		return nil, err
	}
	moved := map[int64]int64{}
	for _, record := range records {
		if record.Action == odm_model.ApprovalActionTransfer && record.FromUserID > 0 && record.ToUserID > 0 {
			moved[record.FromUserID] = record.ToUserID
		}
	}
	return func(id int64) int64 {
		for i := 0; i < 10; i++ {
			next, ok := moved[id]
			if !ok || next == id {
				break
			}
			id = next
		}
		return id
	}, nil
}

// leadReviewFrozen returns the frozen team members and owner of a round.
func leadReviewFrozen(instance *odm_model.ApprovalInstance) ([]int64, int64, error) {
	steps, err := DecodeApprovalSnapshot(instance.ApproverSnapshot)
	if err != nil {
		return nil, 0, err
	}
	var members []int64
	var owner int64
	for _, step := range steps {
		for _, assignee := range step.Assignees {
			if step.Kind == odm_model.ApprovalStepKindApprove {
				owner = assignee.UserID
			} else {
				members = append(members, assignee.UserID)
			}
		}
	}
	return members, owner, nil
}

// leadReviewRosterDrift compares today's opportunity team and owner with the
// frozen roster of the round. A person who left through the resignation
// handover is not a change: their open task went to the successor, who may
// act on it, and the successor replacing them in the team is expected. Any
// other change returns the reason; "" means no change.
func leadReviewRosterDrift(ctx context.Context, instance *odm_model.ApprovalInstance) (string, error) {
	members, frozenOwner, err := leadReviewFrozen(instance)
	if err != nil {
		return "", err
	}
	handedTo, err := leadReviewHandovers(ctx, instance.ID)
	if err != nil {
		return "", err
	}
	lead, err := odm_model.GetLeadByID(ctx, instance.BusinessID)
	if err != nil {
		return "", err
	}
	project, err := odm_model.GetProjectByID(ctx, lead.ProjectID)
	if err != nil {
		return "", err
	}
	people, err := ListProjectTeamPeople(ctx, project, false)
	if err != nil {
		return "", err
	}
	current := map[int64]string{}
	for _, person := range people {
		current[person.ID] = person.Name
	}
	expected := map[int64]bool{}
	for _, id := range members {
		expected[handedTo(id)] = true
	}
	reasons := make([]string, 0)
	leavers := 0
	for id := range expected {
		if _, ok := current[id]; ok {
			continue
		}
		available, err := leadReviewUserAvailable(ctx, id)
		if err != nil {
			return "", err
		}
		if !available {
			// Left the company after acting: the successor replaced them.
			leavers++
			continue
		}
		name := fmt.Sprintf("#%d", id)
		if u, err := user_model.GetUserByID(ctx, id); err == nil {
			name = u.DisplayName()
		}
		reasons = append(reasons, fmt.Sprintf("%s已不在机会点团队", name))
	}
	joined := make([]string, 0)
	for id, name := range current {
		if !expected[id] {
			joined = append(joined, name)
		}
	}
	if len(joined) > leavers {
		reasons = append(reasons, fmt.Sprintf("机会点团队新增了%s", strings.Join(joined, "、")))
	}
	expectedOwner := handedTo(frozenOwner)
	if project.OwnerID != expectedOwner {
		available, err := leadReviewUserAvailable(ctx, expectedOwner)
		if err != nil {
			return "", err
		}
		if available {
			reasons = append(reasons, "机会点负责人已变更")
		}
	}
	return strings.Join(reasons, "；"), nil
}

// validateLeadReviewDecision runs under the instance lock before an approve
// or return of a lead review task. It never checks how the actor got the
// task, so a successor who received it through the resignation handover can
// act; it only stops an approval when the team or the owner changed since
// the submit (outside the resignation handover). A return is always allowed.
func validateLeadReviewDecision(ctx context.Context, instance *odm_model.ApprovalInstance, task *odm_model.ApprovalTask, action string, actor *user_model.User) error {
	if action != ApprovalUserActionApprove {
		return nil
	}
	drift, err := leadReviewRosterDrift(ctx, instance)
	if err != nil {
		return err
	}
	if drift != "" {
		return approvalRule("机会点团队与提交线索评审时不一致：%s。请联系申请人撤回本轮评审，按最新团队重新提交；已确认的记录保留在本轮", drift)
	}
	return nil
}

// resolveLeadReviewStep picks the approver of the owner step when it is
// created: the frozen owner, or the person the frozen owner's work was handed
// over to on resignation (their team task's receiver, else the opportunity's
// current owner).
func resolveLeadReviewStep(ctx context.Context, instance *odm_model.ApprovalInstance, step *ApprovalStepSnapshot) error {
	if step.Kind != odm_model.ApprovalStepKindApprove || len(step.Assignees) != 1 {
		return nil
	}
	frozen := step.Assignees[0].UserID
	available, err := leadReviewUserAvailable(ctx, frozen)
	if err != nil || available {
		return err
	}
	handedTo, err := leadReviewHandovers(ctx, instance.ID)
	if err != nil {
		return err
	}
	successor := handedTo(frozen)
	if successor == frozen {
		lead, err := odm_model.GetLeadByID(ctx, instance.BusinessID)
		if err != nil {
			return err
		}
		project, err := odm_model.GetProjectByID(ctx, lead.ProjectID)
		if err != nil {
			return err
		}
		successor = project.OwnerID
	}
	if successor <= 0 || successor == frozen {
		return nil
	}
	if ok, err := leadReviewUserAvailable(ctx, successor); err != nil || !ok {
		return err
	}
	user, err := user_model.GetUserByID(ctx, successor)
	if err != nil {
		return err
	}
	step.Assignees = []ApprovalAssignee{{UserID: user.ID, UserName: user.DisplayName()}}
	return nil
}

// errLeadReviewNotSettled refuses ordinary writes on a lead whose lead
// review has not been approved: it is maintained through its lead draft.
var errLeadReviewNotSettled = errors.New("线索评审通过前，线索和首批工作事项只能在线索草稿中修改，评审中的内容已锁定")

// ensureLeadReviewSettled refuses ordinary writes on an unapproved T34
// lead. Leads created before T34 are not affected.
func ensureLeadReviewSettled(ctx context.Context, lead *odm_model.Lead) error {
	if lead == nil || lead.IsApproved {
		return nil
	}
	latest, err := odm_model.GetLatestApprovalInstanceByBusiness(ctx, "lead", lead.ID)
	if err != nil {
		return err
	}
	if latest != nil && latest.FlowKind == odm_model.ApprovalFlowKindLeadReview {
		return errLeadReviewNotSettled
	}
	return nil
}

// IsLeadInReview reports whether the lead is an unapproved T34 lead; the
// pages send its writes to the lead draft.
func IsLeadInReview(ctx context.Context, lead *odm_model.Lead) bool {
	return ensureLeadReviewSettled(ctx, lead) != nil
}

// applyLeadReviewApproved makes the whole sheet effective in the decision
// transaction, after the lead row was approved: every initial work item of
// the round is approved and records its T05 effective event, and the draft
// is closed.
func applyLeadReviewApproved(ctx context.Context, instance *odm_model.ApprovalInstance, operatorID int64) error {
	items, err := ListLeadReviewRequirements(ctx, instance.ID)
	if err != nil {
		return err
	}
	for _, item := range items {
		if item.IsApproved {
			continue
		}
		if _, err := db.GetEngine(ctx).Exec("UPDATE odm_work_item SET is_approved = ? WHERE id = ?", true, item.ID); err != nil {
			return fmt.Errorf("工作事项生效失败：%w", err)
		}
		if err := emitRequirementEffective(ctx, item.ID, operatorID, instance.TraceID); err != nil {
			return err
		}
	}
	draft, err := odm_model.GetLeadDraftByLeadID(ctx, instance.BusinessID)
	if err != nil {
		return err
	}
	if draft != nil {
		return odm_model.SetLeadDraftState(ctx, draft.ID, odm_model.LeadDraftStatusApproved, 0)
	}
	return nil
}

// releaseLeadReview releases a returned or withdrawn round: the unapproved
// initial work items it generated are removed with their planned action
// items, and the draft becomes editable again with its payload kept. The
// lead stays unapproved and is rewritten from the draft on resubmit.
func releaseLeadReview(ctx context.Context, instance *odm_model.ApprovalInstance) error {
	items, err := ListLeadReviewRequirements(ctx, instance.ID)
	if err != nil {
		return err
	}
	ids := make([]int64, 0, len(items))
	for _, item := range items {
		if !item.IsApproved {
			ids = append(ids, item.ID)
		}
	}
	if len(ids) > 0 {
		e := db.GetEngine(ctx)
		if _, err := e.In("work_item_id", ids).Delete(new(odm_model.ProjectTask)); err != nil {
			return fmt.Errorf("释放本轮工作任务失败：%w", err)
		}
		if _, err := e.In("work_item_id", ids).Delete(new(odm_model.RequirementProcessItem)); err != nil {
			return fmt.Errorf("释放本轮任务计划失败：%w", err)
		}
		if _, err := e.In("work_item_id", ids).Delete(new(odm_model.RequirementProcessInstance)); err != nil {
			return fmt.Errorf("释放本轮任务计划失败：%w", err)
		}
		if _, err := e.In("work_item_id", ids).Delete(new(odm_model.RequirementLead)); err != nil {
			return fmt.Errorf("释放本轮工作事项关联失败：%w", err)
		}
		if _, err := e.In("id", ids).Where("is_approved = ?", false).Delete(new(odm_model.ProjectRequirement)); err != nil {
			return fmt.Errorf("释放本轮工作事项失败：%w", err)
		}
	}
	draft, err := odm_model.GetLeadDraftByLeadID(ctx, instance.BusinessID)
	if err != nil {
		return err
	}
	if draft != nil && draft.Status == odm_model.LeadDraftStatusSubmitted {
		return odm_model.SetLeadDraftState(ctx, draft.ID, odm_model.LeadDraftStatusDraft, 0)
	}
	return nil
}

// leadReviewTrustedKey marks the transaction of a lead review submission.
// Inside it the lead and the initial work items of that submission are
// unapproved and have no approval instance of their own, so the ordinary
// read checks (approval visibility) would hide them from the applicant.
// The submission already checked the draft, the opportunity and the team,
// so its internal reads load those records directly.
type leadReviewTrustedKey struct{}

type leadReviewTrustedScope struct {
	leadID     int64
	instanceID int64
}

func withLeadReviewTrusted(ctx context.Context, leadID, instanceID int64) context.Context {
	return context.WithValue(ctx, leadReviewTrustedKey{}, &leadReviewTrustedScope{leadID: leadID, instanceID: instanceID})
}

func leadReviewTrustedOf(ctx context.Context) *leadReviewTrustedScope {
	scope, _ := ctx.Value(leadReviewTrustedKey{}).(*leadReviewTrustedScope)
	return scope
}

// leadReviewTrustsRequirement reports whether the requirement is an initial
// work item of the lead review submission running in this transaction.
func leadReviewTrustsRequirement(ctx context.Context, requirement *odm_model.ProjectRequirement) bool {
	scope := leadReviewTrustedOf(ctx)
	return scope != nil && requirement != nil && scope.instanceID > 0 && requirement.LeadReviewInstanceID == scope.instanceID
}

// leadReviewTrustsLead reports whether the lead is the one of the lead
// review submission running in this transaction.
func leadReviewTrustsLead(ctx context.Context, leadID int64) bool {
	scope := leadReviewTrustedOf(ctx)
	return scope != nil && leadID > 0 && scope.leadID == leadID
}

// getLeadForFill reads a lead for schema defaults: with the reader's
// permission normally, directly for the lead of a trusted lead review
// submission.
func getLeadForFill(ctx context.Context, doer *user_model.User, id int64) (*odm_model.Lead, error) {
	if leadReviewTrustsLead(ctx, id) {
		return odm_model.GetLeadByID(ctx, id)
	}
	return GetReadableLead(ctx, doer, id)
}
