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

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
)

// RequirementChoice is one option of the original-requirement picker. It does
// not embed a model pointer.
type RequirementChoice struct {
	ID              int64
	RequirementCode string
	Title           string
}

// RequirementSourceView is the original requirement shown on a change
// requirement, without embedding a model pointer.
type RequirementSourceView struct {
	ID              int64
	RequirementCode string
	Title           string
	URL             string
	Readable        bool
	UnavailableText string
}

// ProcessSkippedItem is one skipped action item stored in skipped_json.
type ProcessSkippedItem struct {
	Key    string `json:"key"`
	Title  string `json:"title"`
	Reason string `json:"reason"`
}

// RequirementKeptItem is one confirmed action item of a change requirement.
type RequirementKeptItem struct {
	Key   string
	Title string
}

// RequirementHeritageView is the nature, original requirement and inherited
// versions shown on the detail and approval pages. It does not embed a
// model pointer.
type RequirementHeritageView struct {
	Nature          string
	NatureLabel     string
	IsChange        bool
	Source          *RequirementSourceView
	SchemaVersion   int
	TemplateVersion int
	TemplateName    string
	Skipped         []ProcessSkippedItem
	Kept            []RequirementKeptItem
	Title           string
	Description     string
	DetailURL       string
}

// inheritedProcess is the original requirement's saved template and snapshot.
type inheritedProcess struct {
	Instance *odm_model.RequirementProcessInstance
	Template *odm_model.RequirementProcessTemplate
	Items    []*ProcessInstanceItem
}

// normalizeRequirementNature accepts only new or change; empty becomes new.
func normalizeRequirementNature(nature string) (string, error) {
	nature = strings.TrimSpace(nature)
	if nature == "" {
		return odm_model.RequirementNatureNew, nil
	}
	if !odm_model.IsValidRequirementNature(nature) {
		return "", fmt.Errorf("工作事项性质只能是新增或变更")
	}
	return nature, nil
}

// applyNewRequirementNature validates nature and the original requirement of
// a new record. On a change it returns the original requirement and overwrites
// the category with the original's category; a posted category that differs
// is rejected. New requirements must not carry a source id.
func applyNewRequirementNature(ctx context.Context, doer *user_model.User, input *RequirementInput) (*odm_model.ProjectRequirement, error) {
	if input == nil {
		return nil, fmt.Errorf("工作事项参数无效")
	}
	nature, err := normalizeRequirementNature(input.Nature)
	if err != nil {
		return nil, err
	}
	input.Nature = nature
	if nature == odm_model.RequirementNatureNew {
		if input.SourceRequirementID != 0 {
			return nil, fmt.Errorf("新增工作事项不能关联原工作事项")
		}
		input.SourceRequirementID = 0
		return nil, nil
	}
	if input.SourceRequirementID <= 0 {
		return nil, fmt.Errorf("变更工作事项必须关联原工作事项")
	}
	source, err := odm_model.GetProjectRequirementByID(ctx, input.SourceRequirementID)
	if err != nil {
		if isMissingRequirementError(err) {
			return nil, fmt.Errorf("原工作事项不存在")
		}
		return nil, err
	}
	if err := EnsureCanReadRequirement(ctx, doer, source); err != nil {
		return nil, fmt.Errorf("无权读取所选原工作事项")
	}
	leadIDs, err := odm_model.ListLeadIDsByRequirement(ctx, source.ID)
	if err != nil {
		return nil, err
	}
	sameLead := false
	for _, leadID := range leadIDs {
		if leadID == input.LeadID {
			sameLead = true
			break
		}
	}
	if !sameLead {
		return nil, fmt.Errorf("原工作事项与本次需求必须属于同一条线索")
	}
	if source.RequirementTypeID <= 0 {
		return nil, fmt.Errorf("原工作事项没有工作事项分类，不能登记变更")
	}
	if input.RequirementTypeID > 0 && input.RequirementTypeID != source.RequirementTypeID {
		return nil, fmt.Errorf("变更工作事项的分类必须与原工作事项一致")
	}
	if name := strings.TrimSpace(input.RequirementType); name != "" && name != source.RequirementType {
		return nil, fmt.Errorf("变更工作事项的分类必须与原工作事项一致")
	}
	input.RequirementTypeID = source.RequirementTypeID
	input.RequirementType = source.RequirementType
	return source, nil
}

func isMissingRequirementError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return msg == "工作事项不存在" || msg == "工作事项ID无效"
}

// loadInheritedProcess reads the original requirement's first-round process
// instance and its published template, including a template that is no
// longer enabled. A missing instance is always an error.
func loadInheritedProcess(ctx context.Context, source *odm_model.ProjectRequirement) (*inheritedProcess, error) {
	if source == nil || source.ID <= 0 {
		return nil, fmt.Errorf("原工作事项不存在")
	}
	instance, err := odm_model.GetRequirementProcessInstance(ctx, source.ID, processFirstRound)
	if err != nil {
		return nil, err
	}
	if instance == nil {
		return nil, fmt.Errorf("原工作事项没有保存行动项快照，不能登记变更")
	}
	tpl, err := inheritedProcessTemplate(ctx, source, instance)
	if err != nil {
		return nil, err
	}
	items, err := ParseProcessInstanceItems(instance.ItemsJSON)
	if err != nil {
		return nil, fmt.Errorf("原工作事项没有保存行动项快照，不能登记变更")
	}
	return &inheritedProcess{Instance: instance, Template: tpl, Items: items}, nil
}

func inheritedProcessTemplate(ctx context.Context, source *odm_model.ProjectRequirement, instance *odm_model.RequirementProcessInstance) (*odm_model.RequirementProcessTemplate, error) {
	version := instance.TemplateVersion
	var tpl *odm_model.RequirementProcessTemplate
	var err error
	if instance.TemplateID > 0 {
		tpl, err = odm_model.GetRequirementProcessTemplateByID(ctx, instance.TemplateID)
		if err != nil {
			return nil, fmt.Errorf("无法读取原工作事项保存的行动项模板 v%d：%w", version, err)
		}
	}
	if tpl == nil || tpl.RequirementTypeID != source.RequirementTypeID || (version > 0 && tpl.Version != version) {
		if version > 0 {
			found, findErr := odm_model.GetRequirementProcessTemplate(ctx, source.RequirementTypeID, version)
			if findErr != nil {
				return nil, fmt.Errorf("无法读取原工作事项保存的行动项模板 v%d：%w", version, findErr)
			}
			tpl = found
		}
	}
	if tpl == nil || !tpl.IsPublished() {
		if version <= 0 {
			version = 0
		}
		return nil, fmt.Errorf("无法读取原工作事项保存的行动项模板 v%d：模板不存在或尚未发布", version)
	}
	return tpl, nil
}

// ParseProcessInstanceItems decodes a requirement process snapshot.
// An empty value is an empty list, not an error.
func ParseProcessInstanceItems(raw string) ([]*ProcessInstanceItem, error) {
	if strings.TrimSpace(raw) == "" {
		return []*ProcessInstanceItem{}, nil
	}
	items := make([]*ProcessInstanceItem, 0)
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, err
	}
	return items, nil
}

func parseProcessSkippedItems(raw string) ([]ProcessSkippedItem, error) {
	if strings.TrimSpace(raw) == "" {
		return []ProcessSkippedItem{}, nil
	}
	items := make([]ProcessSkippedItem, 0)
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, err
	}
	return items, nil
}

func marshalProcessSkippedItems(items []ProcessSkippedItem) (string, error) {
	if len(items) == 0 {
		return "", nil
	}
	data, err := json.Marshal(items)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// ListLeadRequirementChoices returns every readable requirement of the lead,
// newest first, for the original-requirement picker.
func ListLeadRequirementChoices(ctx context.Context, doer *user_model.User, leadID int64) ([]*RequirementChoice, error) {
	if leadID <= 0 {
		return []*RequirementChoice{}, nil
	}
	scope, err := requirementScope(ctx, doer)
	if err != nil {
		return nil, err
	}
	items, err := odm_model.ListAllRequirementsByCond(ctx, odm_model.LeadRequirementCond(leadID), scope)
	if err != nil {
		return nil, err
	}
	choices := make([]*RequirementChoice, 0, len(items))
	for _, item := range items {
		choices = append(choices, &RequirementChoice{
			ID: item.ID, RequirementCode: item.RequirementCode, Title: item.Title,
		})
	}
	return choices, nil
}

// RequirementExtFormForChange renders the original requirement's schema
// version for a new change requirement. It does not copy the original
// extension values. Create-time defaults are applied when nothing was posted.
func RequirementExtFormForChange(ctx context.Context, source *odm_model.ProjectRequirement, posted url.Values, errs FieldErrors, fill *SchemaFillContext) (*RequirementExtFormSection, error) {
	if source == nil {
		return nil, fmt.Errorf("原工作事项不存在")
	}
	if source.SchemaVersion <= 0 {
		return nil, nil
	}
	doc, err := RequirementSchemaDocument(ctx, source)
	if err != nil {
		return &RequirementExtFormSection{
			CategoryID: source.RequirementTypeID, CategoryName: source.RequirementType,
			SchemaVersion: source.SchemaVersion, LoadError: err.Error(),
		}, nil
	}
	if doc == nil {
		return nil, nil
	}
	// V2.18: a change registers with the original's schema version and the
	// initiation of the original's first-round template.
	initiation, err := storedRequirementInitiation(ctx, source)
	var formDoc *SchemaDocument
	if err == nil {
		formDoc, err = requirementFormDocument(doc, initiation)
	}
	if err != nil {
		return &RequirementExtFormSection{
			CategoryID: source.RequirementTypeID, CategoryName: source.RequirementType,
			SchemaVersion: source.SchemaVersion, LoadError: err.Error(), Initiation: initiation != nil,
		}, nil
	}
	values := map[string]any{}
	if posted != nil {
		values = formDoc.ReadForm(posted, RequirementExtPrefix(source.RequirementTypeID))
	} else if fill != nil {
		for key, value := range PreviewSchemaDefaults(ctx, fill, formDoc) {
			values[key] = value
		}
	}
	return &RequirementExtFormSection{
		CategoryID: source.RequirementTypeID, CategoryName: source.RequirementType,
		SchemaVersion: source.SchemaVersion,
		Fields:        requirementFormFields(formDoc, source.RequirementTypeID, values, errs),
		Initiation:    initiation != nil,
	}, nil
}

// LoadRequirementHeritage returns the nature, original requirement and
// inherited versions of a saved requirement. An unreadable original is
// described in place; it does not fail the page.
func LoadRequirementHeritage(ctx context.Context, doer *user_model.User, item *odm_model.ProjectRequirement) (*RequirementHeritageView, error) {
	if item == nil {
		return nil, fmt.Errorf("工作事项不存在")
	}
	view := &RequirementHeritageView{
		Nature:        item.Nature,
		NatureLabel:   odm_model.RequirementNatureLabel(item.Nature),
		IsChange:      item.IsChange(),
		SchemaVersion: item.SchemaVersion,
		Title:         item.Title,
		Description:   item.Description,
		DetailURL:     requirementDetailURL(item.ID),
		Skipped:       []ProcessSkippedItem{},
		Kept:          []RequirementKeptItem{},
	}
	if item.IsChange() && item.SourceRequirementID > 0 {
		sourceView, err := loadRequirementSourceView(ctx, doer, item.SourceRequirementID)
		if err != nil {
			return nil, err
		}
		view.Source = sourceView
	}
	instance, err := odm_model.GetRequirementProcessInstance(ctx, item.ID, processFirstRound)
	if err != nil {
		return nil, err
	}
	if instance != nil {
		view.TemplateVersion = instance.TemplateVersion
		if instance.TemplateID > 0 {
			if tpl, tplErr := odm_model.GetRequirementProcessTemplateByID(ctx, instance.TemplateID); tplErr == nil && tpl != nil {
				view.TemplateName = tpl.Name
			}
		}
		skipped, err := parseProcessSkippedItems(instance.SkippedJSON)
		if err != nil {
			return nil, fmt.Errorf("读取跳过行动项失败：%w", err)
		}
		view.Skipped = skipped
		kept, err := ParseProcessInstanceItems(instance.ItemsJSON)
		if err != nil {
			return nil, fmt.Errorf("读取行动项快照失败：%w", err)
		}
		for _, row := range kept {
			if row == nil {
				continue
			}
			view.Kept = append(view.Kept, RequirementKeptItem{Key: row.Key, Title: row.Title})
		}
	}
	return view, nil
}

func loadRequirementSourceView(ctx context.Context, doer *user_model.User, sourceID int64) (*RequirementSourceView, error) {
	source, err := odm_model.GetProjectRequirementByID(ctx, sourceID)
	if err != nil {
		if isMissingRequirementError(err) {
			return &RequirementSourceView{ID: sourceID, UnavailableText: "原工作事项不存在或已不可见"}, nil
		}
		return nil, err
	}
	view := &RequirementSourceView{ID: source.ID, RequirementCode: source.RequirementCode, Title: source.Title}
	if err := EnsureCanReadRequirement(ctx, doer, source); err != nil {
		view.UnavailableText = "无权读取所选原工作事项"
		return view, nil
	}
	view.Readable = true
	view.URL = requirementDetailURL(source.ID)
	return view, nil
}

func requirementDetailURL(id int64) string {
	return setting.AppSubURL + "/odm/work-items/" + strconv.FormatInt(id, 10)
}

// changeRequirementSchema returns the schema version saved on the original
// requirement. A missing historical document is an error; version 0 is not.
func changeRequirementSchema(ctx context.Context, source *odm_model.ProjectRequirement) (*SchemaDocument, int, error) {
	if source == nil {
		return nil, 0, fmt.Errorf("原工作事项不存在")
	}
	if source.SchemaVersion <= 0 {
		return nil, 0, nil
	}
	doc, err := RequirementSchemaDocument(ctx, source)
	if err != nil {
		return nil, 0, fieldConfigError(fmt.Errorf("无法读取原工作事项保存的需求 Schema 版本 v%d：%w", source.SchemaVersion, err))
	}
	return doc, source.SchemaVersion, nil
}
