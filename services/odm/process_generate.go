// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// Action items on requirement creation (PRD §26.4, SDD §26.4).
//
// The new requirement form shows the active template of the selected
// category. Before saving, the creator may drop items, add manual items and
// change order, assignee and plan dates. Saving the requirement records the
// template version and the confirmed item list (RequirementProcessInstance)
// and creates planned tasks in the same transaction. When a task category
// schema has relation auto-fill paths that match several source records,
// one planned task is created per source record. Every task carries its
// instance, item, template version, source record and a snapshot of its
// start and completion configuration, so later template versions never
// change it. Generation is idempotent per requirement + template version +
// item + round + source. Categories without a template keep the existing flow.

// Form names of the action item card.
const (
	ProcessFormTemplate = "process.template_id"
	ProcessFormKeys     = "process.keys"
	// ProcessManualLimit is the most manual action items one requirement
	// may add on the form; the 「+」 button is disabled at the limit.
	ProcessManualLimit = 3
	processFirstRound  = 1
)

// RequirementProcessItemInput is one confirmed row of the action item card.
type RequirementProcessItemInput struct {
	Key          string
	Manual       bool
	Include      bool
	Title        string
	TaskTypeID   int64
	AssigneeID   int64
	AssigneeName string // retained for source compatibility; assignments use AssigneeID only
	StartDate    string
	DueDate      string
	SortOrder    int
	SkipReason   string
}

// RequirementProcessSelection is the confirmed action item list of a new
// requirement.
type RequirementProcessSelection struct {
	TemplateID int64
	Items      []*RequirementProcessItemInput
}

// Item returns the posted row with the key, or nil.
func (s *RequirementProcessSelection) Item(key string) *RequirementProcessItemInput {
	if s == nil {
		return nil
	}
	for _, item := range s.Items {
		if item.Key == key {
			return item
		}
	}
	return nil
}

func processUsesActionDefinitions(cfg *ProcessTemplateConfig) bool {
	for _, item := range cfg.Items {
		if item != nil && (item.Target != nil || item.TaskType == "") {
			return true
		}
	}
	return false
}

// processManualIndex returns N of a manual row key "manual_N", or 0 when the
// key is not a manual key. Rows are added and removed on the page, so the
// indexes need not be contiguous.
func processManualIndex(key string) int {
	rest, ok := strings.CutPrefix(key, "manual_")
	if !ok {
		return 0
	}
	index, err := strconv.Atoi(rest)
	if err != nil || index <= 0 || strconv.Itoa(index) != rest {
		return 0
	}
	return index
}

// ReadRequirementProcessSelection reads the action item card; nil when the
// form has no card (a category without a template).
func ReadRequirementProcessSelection(form url.Values) *RequirementProcessSelection {
	templateID, _ := strconv.ParseInt(strings.TrimSpace(form.Get(ProcessFormTemplate)), 10, 64)
	if templateID <= 0 {
		return nil
	}
	sel := &RequirementProcessSelection{TemplateID: templateID}
	seen := map[string]bool{}
	for _, key := range form[ProcessFormKeys] {
		key = strings.TrimSpace(key)
		if key == "" || seen[key] || (strings.HasPrefix(key, "manual_") && processManualIndex(key) == 0) {
			continue
		}
		seen[key] = true
		order, _ := strconv.Atoi(strings.TrimSpace(form.Get("process.order." + key)))
		typeID, _ := strconv.ParseInt(strings.TrimSpace(form.Get("process.type."+key)), 10, 64)
		assigneeID, _ := strconv.ParseInt(strings.TrimSpace(form.Get("process.assignee_id."+key)), 10, 64)
		item := &RequirementProcessItemInput{
			Key:        key,
			Manual:     strings.HasPrefix(key, "manual_"),
			Include:    form.Get("process.include."+key) != "",
			Title:      strings.TrimSpace(form.Get("process.title." + key)),
			TaskTypeID: typeID,
			AssigneeID: assigneeID,
			StartDate:  strings.TrimSpace(form.Get("process.start." + key)),
			DueDate:    strings.TrimSpace(form.Get("process.due." + key)),
			SortOrder:  order,
			SkipReason: strings.TrimSpace(form.Get("process.skip_reason." + key)),
		}
		if item.Manual && form.Has("process.title."+key) {
			// A new manual row has a title input. An inherited manual row
			// uses the same include checkbox as the other inherited rows.
			item.Include = item.Title != ""
		}
		sel.Items = append(sel.Items, item)
	}
	return sel
}

// ProcessFormRow is one row of the action item card.
type ProcessFormRow struct {
	Key             string
	Manual          bool
	Include         bool
	Title           string
	TaskTypeID      int64
	TaskTypeName    string
	SuggestedRole   string
	AssigneeRule    string
	AssigneeID      int64
	AssigneeDefault string
	AssigneePosted  bool
	StartDate       string
	DueDate         string
	SortOrder       int
	Conditions      []string
	CompleteFields  []string
	SkipReason      string
}

// ProcessFormSection is the action item card of one requirement category.
type ProcessFormSection struct {
	CategoryID int64
	TemplateID int64
	Version    int
	Name       string
	Rows       []*ProcessFormRow
	TaskTypes  []*odm_model.TaskType
	// ManualCount, ManualLimit and NextManualIndex drive the 「+」 button:
	// manual rows are added on the page with key manual_<NextManualIndex>.
	ManualCount     int
	ManualLimit     int
	NextManualIndex int
	// Today is the default plan date of an added manual row.
	Today string
}

// ProcessAssigneeRuleLabel describes a default assignee rule.
func ProcessAssigneeRuleLabel(rule string) string {
	switch rule {
	case ProcessAssigneeCreator:
		return "工作事项创建人"
	case ProcessAssigneeUser:
		return "指定用户"
	}
	return "工作事项负责人"
}

// BuildRequirementProcessForm returns the action item card of every category
// with an active template. Posted rows keep the creator's input; otherwise
// the dates start from today plus the item offsets.
func BuildRequirementProcessForm(ctx context.Context, types []*odm_model.RequirementType, posted *RequirementProcessSelection) ([]*ProcessFormSection, error) {
	taskTypes, err := odm_model.ListTaskTypes(ctx)
	if err != nil {
		return nil, err
	}
	enabledTypes := make([]*odm_model.TaskType, 0, len(taskTypes))
	for _, item := range taskTypes {
		if item.Enabled {
			enabledTypes = append(enabledTypes, item)
		}
	}
	today := time.Now()
	sections := make([]*ProcessFormSection, 0)
	for _, typ := range types {
		tpl, err := odm_model.GetActiveRequirementProcessTemplate(ctx, typ.ID)
		if err != nil {
			return nil, err
		}
		if tpl == nil {
			continue
		}
		cfg, err := ParseProcessTemplateConfig(tpl.ConfigJSON)
		if err != nil {
			return nil, err
		}
		section := &ProcessFormSection{
			CategoryID: typ.ID, TemplateID: tpl.ID, Version: tpl.Version, Name: tpl.Name, TaskTypes: enabledTypes,
			ManualLimit: ProcessManualLimit, NextManualIndex: 1, Today: today.Format("2006-01-02"),
		}
		if processUsesActionDefinitions(cfg) {
			section.ManualLimit = 0
		}
		usePosted := posted != nil && posted.TemplateID == tpl.ID
		for _, item := range cfg.Items {
			row := &ProcessFormRow{
				Key: item.Key, Include: true, Title: item.Title, TaskTypeID: item.TaskTypeID, TaskTypeName: item.TaskTypeName,
				SuggestedRole: item.SuggestedRole, AssigneeRule: ProcessAssigneeRuleLabel(item.Assignee), SortOrder: item.SortOrder,
				StartDate: today.AddDate(0, 0, item.StartOffsetDays).Format("2006-01-02"),
				DueDate:   today.AddDate(0, 0, item.DueOffsetDays).Format("2006-01-02"),
			}
			row.AssigneeDefault = item.Assignee
			if item.Assignee == ProcessAssigneeUser {
				row.AssigneeID = item.AssigneeUserID
			}
			for _, cond := range item.StartConditions {
				row.Conditions = append(row.Conditions, ProcessConditionText(cond))
			}
			for _, field := range item.CompleteTaskFields {
				row.CompleteFields = append(row.CompleteFields, "任务·"+field.Label)
			}
			for _, field := range item.CompleteRequirementFields {
				row.CompleteFields = append(row.CompleteFields, "工作事项·"+field.Label)
			}
			if input := posted.Item(item.Key); usePosted && input != nil {
				row.Include, row.AssigneeID, row.StartDate, row.DueDate, row.SortOrder = input.Include, input.AssigneeID, input.StartDate, input.DueDate, input.SortOrder
				row.AssigneePosted = true
			} else if usePosted {
				row.Include = false
			}
			section.Rows = append(section.Rows, row)
		}
		// Manual rows are not shown by default; after a failed save the rows
		// the creator added are shown again in their posted order.
		if usePosted {
			for _, input := range posted.Items {
				index := processManualIndex(input.Key)
				if !input.Manual || index == 0 {
					continue
				}
				section.Rows = append(section.Rows, &ProcessFormRow{
					Key: input.Key, Manual: true, Include: input.Include, Title: input.Title, TaskTypeID: input.TaskTypeID,
					AssigneeRule: ProcessAssigneeRuleLabel(ProcessAssigneeRequirementOwner), AssigneeID: input.AssigneeID, AssigneePosted: true,
					StartDate: input.StartDate, DueDate: input.DueDate, SortOrder: input.SortOrder,
				})
				section.ManualCount++
				if index >= section.NextManualIndex {
					section.NextManualIndex = index + 1
				}
			}
		}
		sections = append(sections, section)
	}
	return sections, nil
}

// BuildChangeRequirementProcessForm builds the action item card of a change
// requirement from the original requirement's saved snapshot. Snapshot items
// are checked by default; skipped items need a reason.
func BuildChangeRequirementProcessForm(ctx context.Context, source *odm_model.ProjectRequirement, posted *RequirementProcessSelection) (*ProcessFormSection, error) {
	inherited, err := loadInheritedProcess(ctx, source)
	if err != nil {
		return nil, err
	}
	taskTypes, err := odm_model.ListTaskTypes(ctx)
	if err != nil {
		return nil, err
	}
	enabledTypes := make([]*odm_model.TaskType, 0, len(taskTypes))
	for _, item := range taskTypes {
		if item.Enabled {
			enabledTypes = append(enabledTypes, item)
		}
	}
	cfg, err := ParseProcessTemplateConfig(inherited.Template.ConfigJSON)
	if err != nil {
		return nil, err
	}
	today := time.Now()
	section := &ProcessFormSection{
		CategoryID: source.RequirementTypeID, TemplateID: inherited.Template.ID, Version: inherited.Template.Version,
		Name: inherited.Template.Name, TaskTypes: enabledTypes,
		ManualLimit: ProcessManualLimit, NextManualIndex: 1, Today: today.Format("2006-01-02"),
	}
	if processUsesActionDefinitions(cfg) {
		section.ManualLimit = 0
	}
	usePosted := posted != nil && posted.TemplateID == inherited.Template.ID
	snapshotKeys := map[string]bool{}
	taskTypeName := map[int64]string{}
	for _, item := range taskTypes {
		if item != nil {
			taskTypeName[item.ID] = item.Name
		}
	}
	for _, snap := range inherited.Items {
		if snap == nil {
			continue
		}
		if snap.Key != "" {
			snapshotKeys[snap.Key] = true
		}
		if index := processManualIndex(snap.Key); index >= section.NextManualIndex {
			section.NextManualIndex = index + 1
		}
		tplItem := cfg.Item(snap.Key)
		// Snapshot items stay skippable rows of this change. They are never
		// shown or generated as newly added manual rows, even when the
		// original requirement added them by hand under a manual_N key.
		row := &ProcessFormRow{
			Key: snap.Key, Manual: false, Include: true, Title: snap.Title, TaskTypeID: snap.TaskTypeID,
			SortOrder: snap.SortOrder,
			StartDate: today.Format("2006-01-02"),
			DueDate:   today.Format("2006-01-02"),
		}
		if tplItem != nil {
			row.TaskTypeName = tplItem.TaskTypeName
			row.SuggestedRole = tplItem.SuggestedRole
			row.AssigneeRule = ProcessAssigneeRuleLabel(tplItem.Assignee)
			row.StartDate = today.AddDate(0, 0, tplItem.StartOffsetDays).Format("2006-01-02")
			row.DueDate = today.AddDate(0, 0, tplItem.DueOffsetDays).Format("2006-01-02")
			row.AssigneeDefault = tplItem.Assignee
			if tplItem.Assignee == ProcessAssigneeUser {
				row.AssigneeID = tplItem.AssigneeUserID
			}
			for _, cond := range tplItem.StartConditions {
				row.Conditions = append(row.Conditions, ProcessConditionText(cond))
			}
			for _, field := range tplItem.CompleteTaskFields {
				row.CompleteFields = append(row.CompleteFields, "任务·"+field.Label)
			}
			for _, field := range tplItem.CompleteRequirementFields {
				row.CompleteFields = append(row.CompleteFields, "工作事项·"+field.Label)
			}
		} else if snap.Config != nil {
			for _, cond := range snap.Config.StartConditions {
				row.Conditions = append(row.Conditions, ProcessConditionText(cond))
			}
			for _, field := range snap.Config.CompleteTaskFields {
				row.CompleteFields = append(row.CompleteFields, "任务·"+field.Label)
			}
			for _, field := range snap.Config.CompleteRequirementFields {
				row.CompleteFields = append(row.CompleteFields, "工作事项·"+field.Label)
			}
		}
		if snap.AssigneeID > 0 {
			row.AssigneeID = snap.AssigneeID
			row.AssigneeDefault = ProcessAssigneeUser
		}
		if row.TaskTypeName == "" && snap.TaskTypeID > 0 {
			row.TaskTypeName = taskTypeName[snap.TaskTypeID]
		}
		if input := posted.Item(snap.Key); usePosted && input != nil {
			row.Include, row.AssigneeID, row.StartDate, row.DueDate, row.SortOrder = input.Include, input.AssigneeID, input.StartDate, input.DueDate, input.SortOrder
			row.AssigneePosted = true
			row.SkipReason = input.SkipReason
		} else if usePosted {
			row.Include = false
		}
		section.Rows = append(section.Rows, row)
	}
	if usePosted {
		for _, input := range posted.Items {
			index := processManualIndex(input.Key)
			if !input.Manual || index == 0 || snapshotKeys[input.Key] {
				continue
			}
			section.Rows = append(section.Rows, &ProcessFormRow{
				Key: input.Key, Manual: true, Include: input.Include, Title: input.Title, TaskTypeID: input.TaskTypeID,
				AssigneeRule: ProcessAssigneeRuleLabel(ProcessAssigneeRequirementOwner), AssigneeID: input.AssigneeID, AssigneePosted: true,
				StartDate: input.StartDate, DueDate: input.DueDate, SortOrder: input.SortOrder,
			})
			section.ManualCount++
			if index >= section.NextManualIndex {
				section.NextManualIndex = index + 1
			}
		}
	}
	return section, nil
}

// ProcessInstanceItem is one confirmed item in the instance snapshot.
type ProcessInstanceItem struct {
	Key                string             `json:"key"`
	Manual             bool               `json:"manual,omitempty"`
	Title              string             `json:"title"`
	TaskTypeID         int64              `json:"task_type_id"`
	AssigneeID         int64              `json:"assignee_id"`
	StartDate          string             `json:"start_date"`
	DueDate            string             `json:"due_date"`
	SortOrder          int                `json:"sort_order"`
	TaskID             int64              `json:"task_id"`
	Config             *ProcessTaskConfig `json:"config,omitempty"`
	WorkGoal           string             `json:"-"`
	AcceptanceCriteria string             `json:"-"`
	// UseStoredTaskSchema and TaskSchemaDoc are only used while generating
	// a change requirement, so the task is created with the recorded schema
	// version instead of the currently active one.
	UseStoredTaskSchema bool            `json:"-"`
	TaskSchemaDoc       *SchemaDocument `json:"-"`
}

// generateRequirementProcess records the instance and creates the planned
// tasks of a new requirement. It runs inside the requirement transaction.
func generateRequirementProcess(ctx context.Context, initiator *user_model.User, requirement *odm_model.ProjectRequirement, sel *RequirementProcessSelection) error {
	if sel == nil || sel.TemplateID <= 0 {
		return nil
	}
	var inherited *inheritedProcess
	var tpl *odm_model.RequirementProcessTemplate
	var err error
	if requirement.IsChange() {
		source, sourceErr := odm_model.GetProjectRequirementByID(ctx, requirement.SourceRequirementID)
		if sourceErr != nil {
			if isMissingRequirementError(sourceErr) {
				return fmt.Errorf("原工作事项不存在")
			}
			return sourceErr
		}
		inherited, err = loadInheritedProcess(ctx, source)
		if err != nil {
			return err
		}
		tpl = inherited.Template
		if sel.TemplateID != tpl.ID {
			return fmt.Errorf("行动项模板不属于原工作事项保存的版本，请刷新页面后重试")
		}
		if !tpl.IsPublished() {
			return fmt.Errorf("无法读取原工作事项保存的行动项模板 v%d：模板未发布", tpl.Version)
		}
	} else {
		tpl, err = odm_model.GetRequirementProcessTemplateByID(ctx, sel.TemplateID)
		if err != nil {
			return err
		}
		if tpl == nil || tpl.RequirementTypeID != requirement.RequirementTypeID {
			return fmt.Errorf("行动项模板不属于所选工作事项分类，请刷新页面后重试")
		}
		if !tpl.IsPublished() || !tpl.Enabled {
			return fmt.Errorf("行动项模板 v%d 已停用或未发布，请刷新页面后重试", tpl.Version)
		}
	}
	cfg, err := ParseProcessTemplateConfig(tpl.ConfigJSON)
	if err != nil {
		return err
	}
	existing, err := odm_model.GetRequirementProcessInstance(ctx, requirement.ID, processFirstRound)
	if err != nil {
		return err
	}
	if existing != nil {
		// Idempotent: the round was generated already.
		return nil
	}

	reqDoc, err := RequirementSchemaDocument(ctx, requirement)
	if err != nil {
		return fieldConfigError(fmt.Errorf("读取工作事项分类 Schema 失败：%w", err))
	}
	var items []*ProcessInstanceItem
	var skipped []ProcessSkippedItem
	if inherited != nil {
		items, skipped, err = resolveChangeProcessItems(ctx, cfg, tpl, requirement, reqDoc, sel, inherited)
	} else {
		items, err = resolveProcessItems(ctx, cfg, tpl, requirement, reqDoc, sel)
	}
	if err != nil {
		return err
	}
	if err := validateProcessTeamAssignments(ctx, initiator, requirement.ProjectID, items); err != nil {
		return err
	}
	skippedJSON, err := marshalProcessSkippedItems(skipped)
	if err != nil {
		return fmt.Errorf("记录跳过行动项失败：%w", err)
	}

	instance := &odm_model.RequirementProcessInstance{
		RequirementID: requirement.ID, Round: processFirstRound, TemplateID: tpl.ID, TemplateVersion: tpl.Version,
		RequirementTypeID: requirement.RequirementTypeID, SkippedJSON: skippedJSON, CreatedBy: initiator.ID,
	}
	if _, err := db.GetEngine(ctx).Insert(instance); err != nil {
		return fmt.Errorf("记录行动项实例失败：%w", err)
	}
	fill := &SchemaFillContext{Doer: initiator, Requirement: requirement}
	generated := 0
	kept := make([]*ProcessInstanceItem, 0, len(items))
	// T09: only one item of a requirement may be split by the chosen BOM
	// lines (one inquiry task per line).
	bomItem := ""
	for _, item := range items {
		sources, err := sourcesForProcessItem(ctx, fill, item)
		if err != nil {
			return err
		}
		if len(sources) == 0 {
			continue
		}
		if sources[0].Object == FillObjectBOM {
			if bomItem != "" {
				return fmt.Errorf("行动项「%s」和「%s」都按 BOM 明细拆分；同一需求中只能有一个行动项按 BOM 明细生成询价任务，请在模板中只保留一个按 requirement.bom 默认填入的行动项", bomItem, item.Title)
			}
			bomItem = item.Title
		}
		for sourceIndex, source := range sources {
			row := &odm_model.RequirementProcessItem{
				InstanceID: instance.ID, RequirementID: requirement.ID, TemplateVersion: tpl.Version,
				ItemKey: item.Key, Round: processFirstRound, SortOrder: item.SortOrder*100 + sourceIndex,
				SourceObject: source.Object, SourceID: source.ID,
			}
			if _, err := db.GetEngine(ctx).Insert(row); err != nil {
				return fmt.Errorf("行动项「%s」已生成过，不能重复生成：%w", item.Title, err)
			}
			start, _ := ParseDate(item.StartDate)
			due, _ := ParseDate(item.DueDate)
			task := &odm_model.ProjectTask{
				TaskCode:   fmt.Sprintf("ODM-TASK-%d", time.Now().UnixNano()+int64(generated)),
				TaskTitle:  processSourceTaskTitle(ctx, item.Title, source),
				TaskTypeID: item.TaskTypeID, WorkGoal: item.WorkGoal, AcceptanceCriteria: item.AcceptanceCriteria,
				RequirementID: requirement.ID, InitiatorID: initiator.ID, AssigneeID: item.AssigneeID,
				StartedAt: start, DueAt: due,
				ProcessInstanceID: instance.ID, ProcessItemID: row.ID, ProcessTemplateID: tpl.ID,
				ProcessTemplateVersion: tpl.Version, ProcessItemKey: item.Key,
				SourceObject: source.Object, SourceID: source.ID,
			}
			if source.Object == FillObjectLead && source.ID > 0 && task.LeadID == 0 {
				task.LeadID = source.ID
			}
			if item.Config != nil {
				data, err := json.Marshal(item.Config)
				if err != nil {
					return err
				}
				task.ProcessConfigJSON = string(data)
			}
			taskOpts := createProjectTaskOptions{
				SubmitToken:        fmt.Sprintf("process:%d:%s:%s:%d", instance.ID, item.Key, source.Object, source.ID),
				DeferExtValidation: true,
				Fill:               fill,
				// The parent work item is the approval boundary for generated
				// action items; do not create a second approval per task.
				SkipApproval:        true,
				UseActionDefinition: item.Config != nil,
			}
			if item.UseStoredTaskSchema {
				taskOpts.UseSchemaVersion = true
				if item.Config != nil {
					taskOpts.SchemaVersion = item.Config.TaskSchemaVersion
				}
				taskOpts.SchemaDoc = item.TaskSchemaDoc
			}
			err := createProjectTask(ctx, initiator, task, nil, taskOpts)
			if err != nil {
				return fmt.Errorf("生成行动项「%s」失败：%w", item.Title, err)
			}
			item.TaskID = task.ID
			if _, err := db.GetEngine(ctx).ID(row.ID).Cols("task_id").Update(&odm_model.RequirementProcessItem{TaskID: task.ID}); err != nil {
				return fmt.Errorf("记录行动项任务失败：%w", err)
			}
			generated++
		}
		kept = append(kept, item)
	}
	items = kept
	data, err := json.Marshal(items)
	if err != nil {
		return err
	}
	if _, err := db.GetEngine(ctx).ID(instance.ID).Cols("items_json", "skipped_json").Update(&odm_model.RequirementProcessInstance{ItemsJSON: string(data), SkippedJSON: skippedJSON}); err != nil {
		return fmt.Errorf("记录行动项实例失败：%w", err)
	}
	return nil
}

// resolveProcessItems merges the template with the creator's adjustments and
// checks assignees, dates and that the configuration still matches the
// schema versions the requirement and the tasks are saved with.
func resolveProcessItems(
	ctx context.Context,
	cfg *ProcessTemplateConfig,
	tpl *odm_model.RequirementProcessTemplate,
	requirement *odm_model.ProjectRequirement,
	reqDoc *SchemaDocument,
	sel *RequirementProcessSelection,
) ([]*ProcessInstanceItem, error) {
	today := time.Now()
	items := make([]*ProcessInstanceItem, 0)
	position := map[string]int{}
	for index, tplItem := range cfg.Items {
		position[tplItem.Key] = index
		input := sel.Item(tplItem.Key)
		if input == nil || !input.Include {
			continue
		}
		item := &ProcessInstanceItem{
			Key: tplItem.Key, Title: tplItem.Title, TaskTypeID: tplItem.TaskTypeID,
			WorkGoal: tplItem.WorkGoal, AcceptanceCriteria: tplItem.AcceptanceCriteria,
			StartDate: input.StartDate, DueDate: input.DueDate, SortOrder: input.SortOrder,
		}
		if item.StartDate == "" {
			item.StartDate = today.AddDate(0, 0, tplItem.StartOffsetDays).Format("2006-01-02")
		}
		if item.DueDate == "" {
			item.DueDate = today.AddDate(0, 0, tplItem.DueOffsetDays).Format("2006-01-02")
		}
		item.AssigneeID = input.AssigneeID
		var taskDoc *SchemaDocument
		var taskVersion int
		if tplItem.TaskTypeID > 0 {
			var err error
			taskDoc, taskVersion, err = activeTaskSchema(ctx, tplItem.TaskTypeID)
			if err != nil {
				return nil, fmt.Errorf("行动项「%s」：%w", tplItem.Title, err)
			}
		}
		if err := checkProcessItemSchemas(tplItem, reqDoc, taskDoc); err != nil {
			return nil, fmt.Errorf("行动项「%s」的配置有误，请联系管理员：%w", tplItem.Title, fieldConfigError(err))
		}
		item.Config = &ProcessTaskConfig{
			TemplateVersion: tpl.Version, ItemKey: tplItem.Key, Title: tplItem.Title, Target: tplItem.Target,
			RequirementSchemaVersion: requirement.SchemaVersion, TaskSchemaVersion: taskVersion,
			StartConditions: tplItem.StartConditions, CompleteTaskFields: tplItem.CompleteTaskFields,
			CompleteRequirementFields: tplItem.CompleteRequirementFields,
		}
		items = append(items, item)
	}
	manualCount := 0
	for _, input := range sel.Items {
		if !input.Manual || !input.Include {
			continue
		}
		if processUsesActionDefinitions(cfg) {
			return nil, fmt.Errorf("请从工作事项配置的行动项安排任务")
		}
		manualCount++
		if manualCount > ProcessManualLimit {
			return nil, fmt.Errorf("手工行动项最多 %d 项", ProcessManualLimit)
		}
		if input.Title == "" {
			return nil, fmt.Errorf("请填写手工行动项标题")
		}
		if utf8.RuneCountInString(input.Title) > 100 {
			return nil, fmt.Errorf("手工行动项「%s」的标题不能超过 100 字", input.Title)
		}
		if input.TaskTypeID <= 0 {
			return nil, fmt.Errorf("手工行动项「%s」请选择任务分类", input.Title)
		}
		item := &ProcessInstanceItem{
			Key: input.Key, Manual: true, Title: input.Title, TaskTypeID: input.TaskTypeID,
			StartDate: input.StartDate, DueDate: input.DueDate, SortOrder: input.SortOrder,
		}
		if item.StartDate == "" {
			item.StartDate = today.Format("2006-01-02")
		}
		if item.DueDate == "" {
			item.DueDate = item.StartDate
		}
		item.AssigneeID = input.AssigneeID
		position[input.Key] = len(cfg.Items) + len(position)
		items = append(items, item)
	}
	for _, item := range items {
		start, err := ParseDate(item.StartDate)
		if err != nil {
			return nil, fmt.Errorf("行动项「%s」的计划开始日期：%w", item.Title, err)
		}
		due, err := ParseDate(item.DueDate)
		if err != nil {
			return nil, fmt.Errorf("行动项「%s」的计划截止日期：%w", item.Title, err)
		}
		if due.Before(start) {
			return nil, fmt.Errorf("行动项「%s」的计划截止日期不能早于开始日期", item.Title)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].SortOrder != items[j].SortOrder {
			return items[i].SortOrder < items[j].SortOrder
		}
		return position[items[i].Key] < position[items[j].Key]
	})
	for index, item := range items {
		item.SortOrder = (index + 1) * 10
	}
	return items, nil
}

// resolveChangeProcessItems keeps the original snapshot items the creator
// did not skip, records skip reasons, and allows new manual items. Inherited
// items use the recorded task schema version, never the currently active one.
func resolveChangeProcessItems(
	ctx context.Context,
	cfg *ProcessTemplateConfig,
	tpl *odm_model.RequirementProcessTemplate,
	requirement *odm_model.ProjectRequirement,
	reqDoc *SchemaDocument,
	sel *RequirementProcessSelection,
	inherited *inheritedProcess,
) ([]*ProcessInstanceItem, []ProcessSkippedItem, error) {
	today := time.Now()
	items := make([]*ProcessInstanceItem, 0)
	skipped := make([]ProcessSkippedItem, 0)
	position := map[string]int{}
	seen := map[string]bool{}
	for index, snap := range inherited.Items {
		if snap == nil || snap.Key == "" || seen[snap.Key] {
			continue
		}
		seen[snap.Key] = true
		position[snap.Key] = index
		title := snap.Title
		input := sel.Item(snap.Key)
		if input == nil || !input.Include {
			reason := ""
			if input != nil {
				reason = strings.TrimSpace(input.SkipReason)
			}
			if reason == "" {
				return nil, nil, fmt.Errorf("跳过行动项「%s」请填写原因", title)
			}
			skipped = append(skipped, ProcessSkippedItem{Key: snap.Key, Title: title, Reason: reason})
			continue
		}
		item := &ProcessInstanceItem{
			Key: snap.Key, Manual: snap.Manual, Title: title, TaskTypeID: snap.TaskTypeID,
			StartDate: input.StartDate, DueDate: input.DueDate, SortOrder: input.SortOrder,
			UseStoredTaskSchema: true,
		}
		if item.StartDate == "" {
			item.StartDate = today.Format("2006-01-02")
		}
		if item.DueDate == "" {
			item.DueDate = item.StartDate
		}
		tplItem := cfg.Item(snap.Key)
		if tplItem != nil {
			item.WorkGoal = tplItem.WorkGoal
			item.AcceptanceCriteria = tplItem.AcceptanceCriteria
			if item.TaskTypeID <= 0 {
				item.TaskTypeID = tplItem.TaskTypeID
			}
		}
		item.AssigneeID = input.AssigneeID
		taskVersion, taskDoc, err := inheritedTaskSchema(ctx, snap)
		if err != nil {
			return nil, nil, err
		}
		checkItem := tplItem
		if checkItem == nil && snap.Config != nil {
			checkItem = &ProcessItem{
				Key: snap.Key, Title: title,
				StartConditions:           snap.Config.StartConditions,
				CompleteTaskFields:        snap.Config.CompleteTaskFields,
				CompleteRequirementFields: snap.Config.CompleteRequirementFields,
			}
		}
		if checkItem != nil {
			if err := checkProcessItemSchemas(checkItem, reqDoc, taskDoc); err != nil {
				return nil, nil, fmt.Errorf("行动项「%s」的配置有误，请联系管理员：%w", title, fieldConfigError(err))
			}
		}
		item.TaskSchemaDoc = taskDoc
		if snap.Config != nil {
			copied := *snap.Config
			copied.TemplateVersion = tpl.Version
			copied.ItemKey = snap.Key
			copied.Title = title
			copied.RequirementSchemaVersion = requirement.SchemaVersion
			copied.TaskSchemaVersion = taskVersion
			item.Config = &copied
		} else if tplItem != nil {
			item.Config = &ProcessTaskConfig{
				TemplateVersion: tpl.Version, ItemKey: snap.Key, Title: title, Target: tplItem.Target,
				RequirementSchemaVersion: requirement.SchemaVersion, TaskSchemaVersion: taskVersion,
				StartConditions: tplItem.StartConditions, CompleteTaskFields: tplItem.CompleteTaskFields,
				CompleteRequirementFields: tplItem.CompleteRequirementFields,
			}
		} else {
			item.Config = &ProcessTaskConfig{
				TemplateVersion: tpl.Version, ItemKey: snap.Key, Title: title,
				RequirementSchemaVersion: requirement.SchemaVersion, TaskSchemaVersion: taskVersion,
			}
		}
		items = append(items, item)
	}
	manualCount := 0
	for _, input := range sel.Items {
		if !input.Manual || !input.Include {
			continue
		}
		if seen[input.Key] {
			continue
		}
		if processUsesActionDefinitions(cfg) {
			return nil, nil, fmt.Errorf("请从工作事项配置的行动项安排任务")
		}
		manualCount++
		if manualCount > ProcessManualLimit {
			return nil, nil, fmt.Errorf("手工行动项最多 %d 项", ProcessManualLimit)
		}
		if input.Title == "" {
			return nil, nil, fmt.Errorf("请填写手工行动项标题")
		}
		if utf8.RuneCountInString(input.Title) > 100 {
			return nil, nil, fmt.Errorf("手工行动项「%s」的标题不能超过 100 字", input.Title)
		}
		if input.TaskTypeID <= 0 {
			return nil, nil, fmt.Errorf("手工行动项「%s」请选择任务分类", input.Title)
		}
		item := &ProcessInstanceItem{
			Key: input.Key, Manual: true, Title: input.Title, TaskTypeID: input.TaskTypeID,
			StartDate: input.StartDate, DueDate: input.DueDate, SortOrder: input.SortOrder,
		}
		if item.StartDate == "" {
			item.StartDate = today.Format("2006-01-02")
		}
		if item.DueDate == "" {
			item.DueDate = item.StartDate
		}
		item.AssigneeID = input.AssigneeID
		position[input.Key] = len(inherited.Items) + len(position)
		items = append(items, item)
	}
	for _, item := range items {
		start, err := ParseDate(item.StartDate)
		if err != nil {
			return nil, nil, fmt.Errorf("行动项「%s」的计划开始日期：%w", item.Title, err)
		}
		due, err := ParseDate(item.DueDate)
		if err != nil {
			return nil, nil, fmt.Errorf("行动项「%s」的计划截止日期：%w", item.Title, err)
		}
		if due.Before(start) {
			return nil, nil, fmt.Errorf("行动项「%s」的计划截止日期不能早于开始日期", item.Title)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].SortOrder != items[j].SortOrder {
			return items[i].SortOrder < items[j].SortOrder
		}
		return position[items[i].Key] < position[items[j].Key]
	})
	for index, item := range items {
		item.SortOrder = (index + 1) * 10
	}
	return items, skipped, nil
}

// inheritedTaskSchema returns the task schema version recorded on the original
// action item or its task. A missing record is an error; version 0 is valid
// and means the original had no task schema.
func inheritedTaskSchema(ctx context.Context, snap *ProcessInstanceItem) (int, *SchemaDocument, error) {
	if snap == nil {
		return 0, nil, fmt.Errorf("行动项无效")
	}
	version := -1
	if snap.Config != nil {
		version = snap.Config.TaskSchemaVersion
	} else if snap.TaskID > 0 {
		task, err := GetProjectTaskByID(ctx, snap.TaskID)
		if err != nil {
			return 0, nil, fmt.Errorf("行动项「%s」的配置有误，请联系管理员：%w", snap.Title, fieldConfigError(err))
		}
		if cfg, err := ParseProcessTaskConfig(task.ProcessConfigJSON); err == nil && cfg != nil {
			version = cfg.TaskSchemaVersion
		} else {
			version = task.SchemaVersion
		}
	}
	if version < 0 {
		return 0, nil, fmt.Errorf("行动项「%s」的配置有误，请联系管理员：%w", snap.Title, fieldConfigError(errors.New("task schema version not saved")))
	}
	if version == 0 {
		return 0, nil, nil
	}
	if snap.TaskTypeID <= 0 {
		return 0, nil, fmt.Errorf("行动项「%s」的配置有误，请联系管理员：%w", snap.Title, fieldConfigError(fmt.Errorf("task schema v%d: task category missing", version)))
	}
	doc, _, err := LoadSchemaDocument(ctx, odm_model.SchemaObjectTask, snap.TaskTypeID, version)
	if err != nil {
		return 0, nil, fmt.Errorf("行动项「%s」的配置有误，请联系管理员：%w", snap.Title, fieldConfigError(fmt.Errorf("task schema v%d: %w", version, err)))
	}
	return version, doc, nil
}

// FillProcessAssigneeDefaults selects a template default only while that
// account is a valid member of the current opportunity team.
func FillProcessAssigneeDefaults(sections []*ProcessFormSection, people []ProjectTeamPerson, creatorID, requirementOwnerID int64) {
	allowed := make(map[int64]bool, len(people))
	for _, person := range people {
		allowed[person.ID] = person.Available
	}
	for _, section := range sections {
		for _, row := range section.Rows {
			if !row.AssigneePosted {
				switch row.AssigneeDefault {
				case ProcessAssigneeCreator:
					row.AssigneeID = creatorID
				case ProcessAssigneeRequirementOwner:
					row.AssigneeID = requirementOwnerID
				}
			}
			if !allowed[row.AssigneeID] {
				row.AssigneeID = 0
			}
		}
	}
}

func validateProcessTeamAssignments(ctx context.Context, actor *user_model.User, projectID int64, items []*ProcessInstanceItem) error {
	if len(items) == 0 {
		return nil
	}
	if projectID <= 0 {
		return fmt.Errorf("行动项必须从所属机会点团队选择负责人，请先将线索关联至已生效的机会点")
	}
	if err := EnsureCanReadProject(ctx, actor, projectID); err != nil {
		return err
	}
	project, err := lockProjectTeamOpportunity(ctx, projectID)
	if err != nil {
		return err
	}
	if !project.IsApproved {
		return fmt.Errorf("所属机会点尚未生效，不能分配行动项")
	}
	_, members, err := loadProjectTeam(ctx, projectID)
	if err != nil {
		return err
	}
	memberIDs := map[int64]bool{project.OwnerID: true}
	for _, member := range members {
		memberIDs[member.UserID] = true
	}
	checked := make(map[int64]bool)
	for _, item := range items {
		if item.AssigneeID <= 0 || !memberIDs[item.AssigneeID] {
			return fmt.Errorf("行动项「%s」：请选择所属机会点团队中的负责人", item.Title)
		}
		if !checked[item.AssigneeID] {
			if _, err := RequireActiveStaff(ctx, item.AssigneeID, "行动项负责人"); err != nil {
				return fmt.Errorf("行动项「%s」：%w", item.Title, err)
			}
			checked[item.AssigneeID] = true
		}
	}
	return nil
}

// checkProcessItemSchemas makes sure every extension field the item
// references exists, with the same type, in the schema version the
// requirement and the task are saved with.
func checkProcessItemSchemas(item *ProcessItem, reqDoc, taskDoc *SchemaDocument) error {
	check := func(doc *SchemaDocument, key, fieldType, label string) error {
		if doc == nil {
			return fieldConfigError(fmt.Errorf("字段「%s」所在的分类没有生效的 Schema", label))
		}
		field := doc.Field(key)
		if field == nil {
			return fieldConfigError(fmt.Errorf("字段「%s」不在当前 Schema 中", label))
		}
		if field.Control != fieldType {
			return fmt.Errorf("字段「%s」的类型已变化", label)
		}
		return nil
	}
	for _, cond := range item.StartConditions {
		if cond.Source == FieldSourceExtension {
			if err := check(reqDoc, cond.Key, cond.FieldType, cond.Label); err != nil {
				return err
			}
		}
	}
	for _, field := range item.CompleteRequirementFields {
		if field.Source == FieldSourceExtension {
			if err := check(reqDoc, field.Key, field.FieldType, field.Label); err != nil {
				return err
			}
		}
	}
	for _, field := range item.CompleteTaskFields {
		if field.Source == FieldSourceExtension {
			if err := check(taskDoc, field.Key, field.FieldType, field.Label); err != nil {
				return err
			}
		}
	}
	return nil
}

// sourcesForProcessItem returns the source records a confirmed action item
// should expand into. A many-relation with no records skips the item when
// every auto-fill field is optional, and fails when a required auto-fill
// field has no source.
func sourcesForProcessItem(ctx context.Context, fill *SchemaFillContext, item *ProcessInstanceItem) ([]SchemaFillSourceRef, error) {
	if item == nil {
		return nil, fmt.Errorf("行动项无效")
	}
	var doc *SchemaDocument
	var err error
	if item.UseStoredTaskSchema {
		doc = item.TaskSchemaDoc
		if doc == nil && item.Config != nil && item.Config.TaskSchemaVersion > 0 {
			doc, _, err = LoadSchemaDocument(ctx, odm_model.SchemaObjectTask, item.TaskTypeID, item.Config.TaskSchemaVersion)
			if err != nil {
				return nil, fmt.Errorf("行动项「%s」的配置有误，请联系管理员：%w", item.Title, fieldConfigError(fmt.Errorf("task schema v%d: %w", item.Config.TaskSchemaVersion, err)))
			}
		}
	} else if item.TaskTypeID > 0 {
		doc, _, err = activeTaskSchema(ctx, item.TaskTypeID)
		if err != nil {
			return nil, fmt.Errorf("行动项「%s」：%w", item.Title, err)
		}
	}
	sources, err := ResolveSchemaFillSources(ctx, fill, doc)
	if err != nil {
		return nil, fmt.Errorf("行动项「%s」：%w", item.Title, err)
	}
	if len(sources) == 0 {
		required := RequiredSchemaFillFields(doc)
		if len(required) > 0 {
			return nil, fmt.Errorf("行动项「%s」：字段「%s」为必填项，默认填入缺少可用的来源", item.Title, formatRequiredFillFields(required))
		}
		return nil, nil
	}
	return sources, nil
}
