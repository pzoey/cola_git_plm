// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// T34: the lead creation page keeps its three steps and the initial work
// items in a private draft. Nothing is written to odm_lead or odm_work_item
// until the draft is submitted for lead review (lead_review.go).

// Lead draft steps.
const (
	LeadDraftStepBasics = 1
	LeadDraftStepDemand = 2
	LeadDraftStepItems  = 3
)

// LeadDraftMaxItems bounds the initial work items of one draft.
const LeadDraftMaxItems = 30

// LeadDraftPayload is the JSON content of a lead draft.
type LeadDraftPayload struct {
	Step int `json:"step"`
	// Step 1: basics.
	Name            string `json:"name"`
	OwnerID         int64  `json:"owner_id"`
	ProductCategory string `json:"product_category"`
	// Step 2: customer demand and commercial terms (saved as text).
	CustomerDemand           string `json:"customer_demand"`
	TargetMarket             string `json:"target_market"`
	UsageScenario            string `json:"usage_scenario"`
	CustomerTargetLaunchDate string `json:"customer_target_launch_date"`
	CustomerConstraints      string `json:"customer_constraints"`
	ReferenceNote            string `json:"reference_note"`
	TargetPriceNote          string `json:"target_price_note"`
	QuantityNote             string `json:"quantity_note"`
	ExpectedAmount           string `json:"expected_amount"`
	ExpectedCloseAt          string `json:"expected_close_at"`
	// Step 3: the initial work items.
	Items []*LeadDraftItem `json:"items"`
}

// LeadDraftItem is one initial work item of a draft. Form keeps the posted
// category extension fields and the action item selection of the category
// template, exactly as the work item registration page posts them.
type LeadDraftItem struct {
	Key                    string              `json:"key"`
	Title                  string              `json:"title"`
	RequirementTypeID      int64               `json:"requirement_type_id"`
	OwnerID                int64               `json:"owner_id"`
	Priority               string              `json:"priority"`
	ExpectedCompletionDate string              `json:"expected_completion_date"`
	ExpectedResult         string              `json:"expected_result"`
	AcceptanceCriteria     string              `json:"acceptance_criteria"`
	Description            string              `json:"description"`
	Form                   map[string][]string `json:"form,omitempty"`
}

// FormValues returns the saved posted form of the item.
func (i *LeadDraftItem) FormValues() url.Values {
	values := url.Values{}
	if i == nil {
		return values
	}
	for key, list := range i.Form {
		values[key] = append([]string(nil), list...)
	}
	return values
}

// RequirementInput turns the item into the input of a new work item of the
// lead; the caller fills customer, opportunity and lead.
func (i *LeadDraftItem) RequirementInput(createdBy int64) RequirementInput {
	form := i.FormValues()
	return RequirementInput{
		Title: strings.TrimSpace(i.Title), RequirementTypeID: i.RequirementTypeID,
		OwnerID: i.OwnerID, Priority: i.Priority, ExpectedCompletionDate: i.ExpectedCompletionDate,
		ExpectedResult: i.ExpectedResult, AcceptanceCriteria: i.AcceptanceCriteria,
		Description: i.Description, CreatedBy: createdBy,
		SourceType: odm_model.RequirementSourceManual, Nature: odm_model.RequirementNatureNew,
		ExtForm: form, Process: ReadRequirementProcessSelection(form),
	}
}

// Item returns the item with key, or nil.
func (p *LeadDraftPayload) Item(key string) *LeadDraftItem {
	if p == nil {
		return nil
	}
	for _, item := range p.Items {
		if item != nil && item.Key == key {
			return item
		}
	}
	return nil
}

// LeadDraftView is a draft with its decoded payload.
type LeadDraftView struct {
	Draft   *odm_model.LeadDraft
	Payload *LeadDraftPayload
	Project *odm_model.Project
}

// DecodeLeadDraftPayload decodes the stored payload; a broken payload starts
// from an empty one so the page still opens.
func DecodeLeadDraftPayload(raw string) *LeadDraftPayload {
	payload := &LeadDraftPayload{Step: LeadDraftStepBasics}
	if strings.TrimSpace(raw) != "" {
		_ = json.Unmarshal([]byte(raw), payload)
	}
	if payload.Step < LeadDraftStepBasics || payload.Step > LeadDraftStepItems {
		payload.Step = LeadDraftStepBasics
	}
	kept := make([]*LeadDraftItem, 0, len(payload.Items))
	for _, item := range payload.Items {
		if item != nil && item.Key != "" {
			kept = append(kept, item)
		}
	}
	payload.Items = kept
	return payload
}

// NewLeadDraftItemKey returns a key that is unique in the draft.
func NewLeadDraftItemKey(payload *LeadDraftPayload) string {
	base := time.Now().UnixNano()
	for n := int64(0); ; n++ {
		key := "i" + strconv.FormatInt(base+n, 36)
		if payload.Item(key) == nil {
			return key
		}
	}
}

// ensureLeadDraftProject checks that the opportunity takes new leads from
// doer: it must be readable, have a customer and an effective team.
func ensureLeadDraftProject(ctx context.Context, doer *user_model.User, projectID int64) (*odm_model.Project, error) {
	if projectID <= 0 {
		return nil, fmt.Errorf("请选择所属机会点")
	}
	if err := EnsureCanReadProject(ctx, doer, projectID); err != nil {
		return nil, err
	}
	project, err := odm_model.GetProjectByID(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("所属机会点无效：%w", err)
	}
	if project.CustomerID <= 0 {
		return nil, fmt.Errorf("所属机会点尚未关联客户，无法创建线索")
	}
	return project, nil
}

// GetLeadDraftForUser returns the draft of its creator.
func GetLeadDraftForUser(ctx context.Context, doer *user_model.User, id int64) (*LeadDraftView, error) {
	if doer == nil {
		return nil, ErrDataScopeDenied
	}
	draft, err := odm_model.GetLeadDraftByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if draft.CreatedBy != doer.ID {
		return nil, ErrDataScopeDenied
	}
	view := &LeadDraftView{Draft: draft, Payload: DecodeLeadDraftPayload(draft.PayloadJSON)}
	if draft.ProjectID > 0 {
		if project, err := odm_model.GetProjectByID(ctx, draft.ProjectID); err == nil {
			view.Project = project
		}
	}
	return view, nil
}

// ListLeadDraftsForUser lists the user's open drafts.
func ListLeadDraftsForUser(ctx context.Context, doer *user_model.User, projectID int64) ([]*LeadDraftView, error) {
	if doer == nil {
		return nil, nil
	}
	drafts, err := odm_model.ListLeadDraftsByCreator(ctx, doer.ID, projectID)
	if err != nil {
		return nil, err
	}
	projects := map[int64]*odm_model.Project{}
	views := make([]*LeadDraftView, 0, len(drafts))
	for _, draft := range drafts {
		view := &LeadDraftView{Draft: draft, Payload: DecodeLeadDraftPayload(draft.PayloadJSON)}
		if draft.ProjectID > 0 {
			project, ok := projects[draft.ProjectID]
			if !ok {
				project, _ = odm_model.GetProjectByID(ctx, draft.ProjectID)
				projects[draft.ProjectID] = project
			}
			view.Project = project
		}
		views = append(views, view)
	}
	return views, nil
}

// SaveLeadDraft creates (id 0) or updates the user's draft. Saving only
// checks lengths and formats; the full check runs on next step and submit.
func SaveLeadDraft(ctx context.Context, doer *user_model.User, id int64, projectID int64, expectedVersion int, payload *LeadDraftPayload) (*odm_model.LeadDraft, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, fmt.Errorf("请先登录")
	}
	if payload == nil {
		return nil, fmt.Errorf("草稿内容无效")
	}
	normalizeLeadDraftPayload(payload)
	if err := checkLeadDraftLengths(payload); err != nil {
		return nil, err
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("保存线索草稿失败：%w", err)
	}
	if id <= 0 {
		if _, err := ensureLeadDraftProject(ctx, doer, projectID); err != nil {
			return nil, err
		}
		draft := &odm_model.LeadDraft{
			ProjectID: projectID, CreatedBy: doer.ID, Title: payload.Name, PayloadJSON: string(data),
			Status: odm_model.LeadDraftStatusDraft,
		}
		if err := odm_model.InsertLeadDraft(ctx, draft); err != nil {
			return nil, err
		}
		return draft, nil
	}
	view, err := GetLeadDraftForUser(ctx, doer, id)
	if err != nil {
		return nil, err
	}
	draft := view.Draft
	if draft.Status != odm_model.LeadDraftStatusDraft {
		return nil, fmt.Errorf("线索评审办理中或已通过，草稿不能修改；退回或撤回后可继续编辑")
	}
	draft.Title, draft.PayloadJSON = payload.Name, string(data)
	if err := odm_model.UpdateLeadDraftPayload(ctx, draft, expectedVersion); err != nil {
		return nil, err
	}
	return draft, nil
}

// DeleteLeadDraftForUser removes the user's draft that was never submitted.
func DeleteLeadDraftForUser(ctx context.Context, doer *user_model.User, id int64) error {
	if doer == nil {
		return ErrDataScopeDenied
	}
	return odm_model.DeleteLeadDraft(ctx, id, doer.ID)
}

func normalizeLeadDraftPayload(p *LeadDraftPayload) {
	trim := func(values ...*string) {
		for _, v := range values {
			*v = strings.TrimSpace(*v)
		}
	}
	trim(&p.Name, &p.ProductCategory, &p.CustomerDemand, &p.TargetMarket, &p.UsageScenario,
		&p.CustomerTargetLaunchDate, &p.CustomerConstraints, &p.ReferenceNote, &p.TargetPriceNote,
		&p.QuantityNote, &p.ExpectedAmount, &p.ExpectedCloseAt)
	for _, item := range p.Items {
		trim(&item.Title, &item.Priority, &item.ExpectedCompletionDate, &item.ExpectedResult,
			&item.AcceptanceCriteria, &item.Description)
	}
}

func checkLeadDraftLengths(p *LeadDraftPayload) error {
	limits := []struct {
		label string
		value string
		max   int
	}{
		{"线索名称", p.Name, 255}, {"目标市场", p.TargetMarket, 255},
		{"客户需求", p.CustomerDemand, 5000}, {"使用场景", p.UsageScenario, 5000},
		{"客户约束", p.CustomerConstraints, 5000}, {"参考说明", p.ReferenceNote, 5000},
		{"目标价格说明", p.TargetPriceNote, 2000}, {"数量说明", p.QuantityNote, 2000},
	}
	for _, limit := range limits {
		if utf8.RuneCountInString(limit.value) > limit.max {
			return fmt.Errorf("%s不能超过 %d 字", limit.label, limit.max)
		}
	}
	if len(p.Items) > LeadDraftMaxItems {
		return fmt.Errorf("首批工作事项最多 %d 项", LeadDraftMaxItems)
	}
	for _, item := range p.Items {
		if utf8.RuneCountInString(item.Title) > 255 {
			return fmt.Errorf("工作事项标题不能超过 255 字")
		}
	}
	return nil
}

// LeadDraftIssue is one problem that blocks the next step or the submit.
type LeadDraftIssue struct {
	Step    int
	ItemKey string
	Message string
}

// ValidateLeadDraftStep checks the fields of one step against the
// opportunity team; it does not write anything.
func ValidateLeadDraftStep(ctx context.Context, project *odm_model.Project, p *LeadDraftPayload, step int) []LeadDraftIssue {
	issues := make([]LeadDraftIssue, 0)
	add := func(msg string, key ...string) {
		issue := LeadDraftIssue{Step: step, Message: msg}
		if len(key) > 0 {
			issue.ItemKey = key[0]
		}
		issues = append(issues, issue)
	}
	switch step {
	case LeadDraftStepBasics:
		if p.Name == "" {
			add("请填写线索名称")
		}
		if p.ProductCategory == "" || !odm_model.IsValidProductCategory(p.ProductCategory) {
			add("请选择产品品类")
		}
		if p.OwnerID <= 0 {
			add("请选择线索负责人")
		} else if !leadDraftTeamHas(ctx, project, p.OwnerID) {
			add("线索负责人须是机会点团队中可办理的成员")
		}
	case LeadDraftStepDemand:
		if p.CustomerDemand == "" {
			add("请填写客户需求")
		}
		if p.CustomerTargetLaunchDate != "" {
			if _, err := ParseDate(p.CustomerTargetLaunchDate); err != nil {
				add("客户目标上市日期格式不正确，请使用 YYYY-MM-DD")
			}
		}
		if p.ExpectedCloseAt != "" {
			if _, err := ParseDate(p.ExpectedCloseAt); err != nil {
				add("预计成交时间格式不正确，请使用 YYYY-MM-DD")
			}
		}
		if _, err := ParseYuanToFen(p.ExpectedAmount); err != nil {
			add("预计金额格式不正确")
		}
	case LeadDraftStepItems:
		if len(p.Items) == 0 {
			add("至少添加 1 项首批工作事项才能提交")
		}
		for _, item := range p.Items {
			for _, msg := range validateLeadDraftItem(ctx, project, item) {
				add(fmt.Sprintf("工作事项「%s」：%s", leadDraftItemLabel(item), msg), item.Key)
			}
		}
	}
	return issues
}

// ValidateLeadDraft checks every step; it is the precheck of the submit.
func ValidateLeadDraft(ctx context.Context, project *odm_model.Project, p *LeadDraftPayload) []LeadDraftIssue {
	issues := make([]LeadDraftIssue, 0)
	for step := LeadDraftStepBasics; step <= LeadDraftStepItems; step++ {
		issues = append(issues, ValidateLeadDraftStep(ctx, project, p, step)...)
	}
	return issues
}

func leadDraftItemLabel(item *LeadDraftItem) string {
	if item == nil || item.Title == "" {
		return "未命名"
	}
	return item.Title
}

// validateLeadDraftItem checks the basic fields of an item; the category
// fields and action items are checked by the work item rules on submit.
func validateLeadDraftItem(ctx context.Context, project *odm_model.Project, item *LeadDraftItem) []string {
	msgs := make([]string, 0)
	if item.Title == "" {
		msgs = append(msgs, "请填写标题")
	}
	if item.RequirementTypeID <= 0 {
		msgs = append(msgs, "请选择工作事项分类")
	} else if typ, err := odm_model.GetRequirementTypeByID(ctx, item.RequirementTypeID); err != nil || typ.Status != "enabled" {
		msgs = append(msgs, "工作事项分类无效或已停用")
	}
	if item.OwnerID <= 0 {
		msgs = append(msgs, "请选择负责人")
	} else if !leadDraftTeamHas(ctx, project, item.OwnerID) {
		msgs = append(msgs, "负责人须是机会点团队中可办理的成员")
	}
	if item.Priority != "" && !odm_model.IsValidRequirementPriority(item.Priority) {
		msgs = append(msgs, "优先级不正确")
	}
	if item.ExpectedCompletionDate == "" {
		msgs = append(msgs, "请填写期望完成日期")
	} else if _, err := ParseDate(item.ExpectedCompletionDate); err != nil {
		msgs = append(msgs, "期望完成日期格式不正确，请使用 YYYY-MM-DD")
	}
	return msgs
}

// leadDraftTeamHas reports whether userID is an available person of the
// opportunity team (owner included).
func leadDraftTeamHas(ctx context.Context, project *odm_model.Project, userID int64) bool {
	if project == nil || userID <= 0 {
		return false
	}
	people, err := ListProjectTeamPeople(ctx, project, false)
	if err != nil {
		return false
	}
	for _, person := range people {
		if person.ID == userID {
			return person.Available
		}
	}
	return false
}

// LeadDraftPreview is the read-only summary on step 3 and on the submit
// confirmation: the team that will confirm and the owner who approves.
type LeadDraftPreview struct {
	Team        []ProjectTeamPerson
	Unavailable []ProjectTeamPerson
	OwnerName   string
	ItemCount   int
	Issues      []LeadDraftIssue
}

// PreviewLeadDraft lists the confirmation team, the approving owner and the
// open issues of the draft.
func PreviewLeadDraft(ctx context.Context, project *odm_model.Project, p *LeadDraftPayload) (*LeadDraftPreview, error) {
	preview := &LeadDraftPreview{ItemCount: len(p.Items)}
	if project == nil {
		return preview, nil
	}
	people, err := ListProjectTeamPeople(ctx, project, false)
	if err != nil {
		return nil, err
	}
	for _, person := range people {
		preview.Team = append(preview.Team, person)
		if !person.Available {
			preview.Unavailable = append(preview.Unavailable, person)
		}
		if person.IsOwner {
			preview.OwnerName = person.Name
		}
	}
	preview.Issues = ValidateLeadDraft(ctx, project, p)
	return preview, nil
}
