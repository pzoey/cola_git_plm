// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	odm_model "gitea.dev/models/odm"
)

// leadStageCodePattern follows the category code rule, limited to the
// VARCHAR(30) column.
var leadStageCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{1,29}$`)

var (
	errLeadStageMissing = errors.New("线索尚未设置业务阶段，不能登记工作事项")
	errLeadStageInvalid = errors.New("线索的业务阶段无效或已停用，不能登记工作事项")
)

// SaveLeadStage creates or updates one lead business stage. typeCodes are
// the codes of the enabled requirement categories the stage may start.
func SaveLeadStage(ctx context.Context, id int64, code, name, status string, sortOrder int, typeCodes []string) error {
	code = strings.TrimSpace(code)
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return fmt.Errorf("阶段名称须为 1 至 100 字")
	}
	enabled := status != "disabled"
	codes, err := normalizeLeadStageTypeCodes(ctx, typeCodes)
	if err != nil {
		return err
	}
	data, err := json.Marshal(codes)
	if err != nil {
		return err
	}
	if id <= 0 {
		if !leadStageCodePattern.MatchString(code) {
			return fmt.Errorf("阶段标识须以小写字母开头，只含小写字母、数字和下划线，长度 2 至 30")
		}
		existing, err := odm_model.GetLeadStageByCode(ctx, code)
		if err != nil {
			return err
		}
		if existing != nil {
			return fmt.Errorf("阶段标识已存在")
		}
		return odm_model.InsertLeadStage(ctx, &odm_model.LeadStage{
			Code: code, Name: name, SortOrder: sortOrder, Enabled: enabled, RequirementTypeCodes: string(data),
		})
	}
	item, err := odm_model.GetLeadStageByID(ctx, id)
	if err != nil {
		return err
	}
	item.Name, item.SortOrder, item.Enabled, item.RequirementTypeCodes = name, sortOrder, enabled, string(data)
	return odm_model.UpdateLeadStage(ctx, item)
}

// normalizeLeadStageTypeCodes keeps each code once and requires an enabled
// requirement category for it.
func normalizeLeadStageTypeCodes(ctx context.Context, typeCodes []string) ([]string, error) {
	types, err := odm_model.ListRequirementTypes(ctx)
	if err != nil {
		return nil, err
	}
	enabled := map[string]bool{}
	for _, typ := range types {
		if typ.Status == "enabled" && typ.Code != "" {
			enabled[typ.Code] = true
		}
	}
	codes := make([]string, 0, len(typeCodes))
	seen := map[string]bool{}
	for _, code := range typeCodes {
		code = strings.TrimSpace(code)
		if code == "" || seen[code] {
			continue
		}
		if !enabled[code] {
			return nil, fmt.Errorf("工作事项分类 %s 不存在或已停用", code)
		}
		seen[code] = true
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return codes, nil
}

// validateLeadBusinessStage accepts an empty stage or an enabled stage. A
// stage the lead already has is kept even if it was disabled since, so other
// fields of the lead can still be edited.
func validateLeadBusinessStage(ctx context.Context, stage, current string) (string, error) {
	stage = strings.TrimSpace(stage)
	if stage == "" || stage == current {
		return stage, nil
	}
	item, err := odm_model.GetLeadStageByCode(ctx, stage)
	if err != nil {
		return "", err
	}
	if item == nil || !item.Enabled {
		return "", fmt.Errorf("线索业务阶段无效或已停用，请选择启用的阶段")
	}
	return stage, nil
}

// ensureLeadStageAllowsCategory checks that the lead's business stage may
// start the requirement category (T01/T03). Without any enabled stage there
// is no restriction.
func ensureLeadStageAllowsCategory(ctx context.Context, lead *odm_model.Lead, category *odm_model.RequirementType) error {
	if lead == nil || category == nil {
		return nil
	}
	hasStages, err := odm_model.HasEnabledLeadStages(ctx)
	if err != nil {
		return err
	}
	if !hasStages {
		return nil
	}
	if strings.TrimSpace(lead.BusinessStage) == "" {
		return errLeadStageMissing
	}
	stage, err := odm_model.GetLeadStageByCode(ctx, lead.BusinessStage)
	if err != nil {
		return err
	}
	if stage == nil || !stage.Enabled {
		return errLeadStageInvalid
	}
	if !stage.AllowsRequirementType(category.Code) {
		return fmt.Errorf("线索阶段「%s」不能发起「%s」", stage.Name, category.Name)
	}
	return nil
}

// LeadRequirementTypeFilter returns the category codes the lead may start,
// for the registration page. filter is false when no stage is enabled or the
// lead is unknown; then the page lists every enabled category. hint is the
// reason when the lead's stage allows nothing (no stage, or a disabled one).
// The check in CreateRequirement decides in every case.
func LeadRequirementTypeFilter(ctx context.Context, lead *odm_model.Lead) (allowed map[string]bool, filter bool, hint string, err error) {
	if lead == nil {
		return nil, false, "", nil
	}
	hasStages, err := odm_model.HasEnabledLeadStages(ctx)
	if err != nil || !hasStages {
		return nil, false, "", err
	}
	allowed = map[string]bool{}
	if strings.TrimSpace(lead.BusinessStage) == "" {
		return allowed, true, errLeadStageMissing.Error(), nil
	}
	stage, err := odm_model.GetLeadStageByCode(ctx, lead.BusinessStage)
	if err != nil {
		return nil, false, "", err
	}
	if stage == nil || !stage.Enabled {
		return allowed, true, errLeadStageInvalid.Error(), nil
	}
	for _, code := range stage.RequirementTypeCodeList() {
		allowed[code] = true
	}
	return allowed, true, "", nil
}
