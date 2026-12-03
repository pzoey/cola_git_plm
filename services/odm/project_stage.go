// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

const (
	StageFieldTargetQuantity    = "target_quantity"
	StageFieldTargetAmountFen   = "target_amount_fen"
	StageFieldOrderQuantity     = "order_quantity"
	StageFieldOrderAmountFen    = "order_amount_fen"
	StageFieldCustomerConfirmed = "customer_confirmed"

	StageOpEQ  = "eq"
	StageOpNE  = "ne"
	StageOpGT  = "gt"
	StageOpGTE = "gte"
	StageOpLT  = "lt"
	StageOpLTE = "lte"
	StageOpIs  = "is"
	StageOpNot = "not"
)

// ProjectStageFieldMeta describes a whitelist field that can be used in conditions or advance forms.
type ProjectStageFieldMeta struct {
	Key        string
	Label      string
	ValueType  string // number, boolean
	Writable   bool
	HelpText   string
	NumberUnit string // "count", "yuan"
}

func ProjectStageFieldCatalog() []ProjectStageFieldMeta {
	return []ProjectStageFieldMeta{
		{Key: StageFieldTargetQuantity, Label: "销售数量目标", ValueType: "number", Writable: true, NumberUnit: "count", HelpText: "机会点上的销售数量目标。"},
		{Key: StageFieldTargetAmountFen, Label: "销售金额目标", ValueType: "number", Writable: true, NumberUnit: "yuan", HelpText: "按元填写，系统按分存储。"},
		{Key: StageFieldOrderQuantity, Label: "订单数量（汇总）", ValueType: "number", Writable: false, NumberUnit: "count", HelpText: "未取消订单的数量合计，只读，不能在推进时手填。"},
		{Key: StageFieldOrderAmountFen, Label: "订单金额（汇总）", ValueType: "number", Writable: false, NumberUnit: "yuan", HelpText: "未取消订单的金额合计，只读，按元比较。"},
		{Key: StageFieldCustomerConfirmed, Label: "客户确认", ValueType: "boolean", Writable: true, HelpText: "客户是否已确认。"},
	}
}

func projectStageFieldMeta(key string) (ProjectStageFieldMeta, bool) {
	for _, item := range ProjectStageFieldCatalog() {
		if item.Key == key {
			return item, true
		}
	}
	return ProjectStageFieldMeta{}, false
}

func numberOperators() []string {
	return []string{StageOpEQ, StageOpNE, StageOpGT, StageOpGTE, StageOpLT, StageOpLTE}
}
func booleanOperators() []string { return []string{StageOpIs, StageOpNot} }

func StageOperatorLabel(op string) string {
	switch op {
	case StageOpEQ:
		return "等于"
	case StageOpNE:
		return "不等于"
	case StageOpGT:
		return "大于"
	case StageOpGTE:
		return "大于等于"
	case StageOpLT:
		return "小于"
	case StageOpLTE:
		return "小于等于"
	case StageOpIs:
		return "是"
	case StageOpNot:
		return "否"
	default:
		return op
	}
}

func formatStageConditionValue(meta ProjectStageFieldMeta, value string) string {
	if meta.ValueType == "boolean" {
		if parseStageBool(value) {
			return "是"
		}
		return "否"
	}
	if meta.NumberUnit == "yuan" {
		fen, err := parseConditionNumber(meta, value)
		if err == nil {
			return FormatFen(fen) + " 元"
		}
	}
	return value
}

type ProjectStageView struct {
	*odm_model.ProjectStageConfig
	Status     string // done, current, upcoming
	InUseCount int64
}

type ProjectStageAdminItem struct {
	*odm_model.ProjectStageConfig
	Conditions []*ProjectStageConditionView
	Fields     []*ProjectStageAdvanceFieldView
	InUseCount int64
	CanDelete  bool
}

type ProjectStageConditionView struct {
	*odm_model.ProjectStageCondition
	FieldLabel    string
	OperatorLabel string
	ValueLabel    string
}

type ProjectStageAdvanceFieldView struct {
	*odm_model.ProjectStageAdvanceField
	FieldLabel string
	ValueType  string
	Writable   bool
}

type ProjectAdvanceContext struct {
	Current       *odm_model.ProjectStageConfig
	Next          *odm_model.ProjectStageConfig
	CanAdvance    bool
	BlockedReason string
	Fields        []*ProjectAdvanceFieldInput
}

type ProjectAdvanceFieldInput struct {
	Key         string
	Label       string
	ValueType   string
	Required    bool
	HelpText    string
	NumberUnit  string
	CurrentText string
}

func resolveUserDisplayName(ctx context.Context, userID int64) string {
	if userID <= 0 {
		return "—"
	}
	if user, err := user_model.GetUserByID(ctx, userID); err == nil {
		if strings.TrimSpace(user.FullName) != "" {
			return user.FullName
		}
		return user.Name
	}
	return fmt.Sprintf("用户 #%d", userID)
}

func loadStageLabelMap(ctx context.Context) map[string]string {
	labels := make(map[string]string, len(projectStageLabels))
	for code, name := range projectStageLabels {
		labels[code] = name
	}
	stages, err := odm_model.ListProjectStageConfigs(ctx)
	if err != nil {
		return labels
	}
	for _, stage := range stages {
		if strings.TrimSpace(stage.Name) != "" {
			labels[stage.Code] = stage.Name
		}
	}
	return labels
}

func ResolveProjectStageLabel(ctx context.Context, code string) string {
	if code == "" {
		return "未设置"
	}
	labels := loadStageLabelMap(ctx)
	if name, ok := labels[code]; ok && name != "" {
		return name
	}
	return code
}

func BuildProjectStageTrack(ctx context.Context, currentCode string) ([]*ProjectStageView, error) {
	stages, err := odm_model.ListProjectStageConfigs(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]*ProjectStageView, 0, len(stages)+1)
	found := false
	passedCurrent := false
	for _, stage := range stages {
		view := &ProjectStageView{ProjectStageConfig: stage, Status: "upcoming"}
		if stage.Code == currentCode {
			view.Status = "current"
			found = true
			passedCurrent = true
		} else if !passedCurrent {
			view.Status = "done"
		}
		views = append(views, view)
	}
	if currentCode != "" && !found {
		views = append([]*ProjectStageView{{
			ProjectStageConfig: &odm_model.ProjectStageConfig{
				Code:        currentCode,
				Name:        ResolveProjectStageLabel(ctx, currentCode),
				Description: "该阶段标识不在当前启用配置中，但机会点仍保留原阶段值。",
			},
			Status: "current",
		}}, views...)
		for i, view := range views {
			if i == 0 {
				continue
			}
			if view.Status == "done" {
				view.Status = "upcoming"
			}
		}
	}
	return views, nil
}

func nextEnabledStage(stages []*odm_model.ProjectStageConfig, currentCode string) *odm_model.ProjectStageConfig {
	if len(stages) == 0 {
		return nil
	}
	seenCurrent := false
	if currentCode == "" {
		seenCurrent = true
	}
	if !seenCurrent {
		for _, stage := range stages {
			if stage.Code == currentCode {
				seenCurrent = true
				continue
			}
			if seenCurrent && stage.Enabled {
				return stage
			}
		}
	}
	if seenCurrent {
		return nil
	}
	// Current code is not in the configured list: fall back to the historical seed order.
	seedOrder := []string{
		odm_model.ProjectStageDemand,
		odm_model.ProjectStageAssessment,
		odm_model.ProjectStageIntention,
		odm_model.ProjectStagePrototyping,
		odm_model.ProjectStageOrdering,
		odm_model.ProjectStageDelivery,
		odm_model.ProjectStageCollection,
		odm_model.ProjectStageClosed,
	}
	position := -1
	for i, code := range seedOrder {
		if code == currentCode {
			position = i
			break
		}
	}
	if position < 0 {
		return nil
	}
	allowed := map[string]int{}
	for i, code := range seedOrder {
		allowed[code] = i
	}
	var next *odm_model.ProjectStageConfig
	nextPos := len(seedOrder) + 1
	for _, stage := range stages {
		if !stage.Enabled {
			continue
		}
		pos, ok := allowed[stage.Code]
		if !ok {
			continue
		}
		if pos > position && pos < nextPos {
			nextPos = pos
			item := stage
			next = item
		}
	}
	return next
}

func currentStageFromList(stages []*odm_model.ProjectStageConfig, code string) *odm_model.ProjectStageConfig {
	for _, stage := range stages {
		if stage.Code == code {
			return stage
		}
	}
	return nil
}

func GetProjectAdvanceContext(ctx context.Context, project *odm_model.Project) (*ProjectAdvanceContext, error) {
	stages, err := odm_model.ListProjectStageConfigs(ctx)
	if err != nil {
		return nil, err
	}
	result := &ProjectAdvanceContext{
		Current: currentStageFromList(stages, project.ProjectStage),
	}
	if result.Current == nil && project.ProjectStage != "" {
		result.Current = &odm_model.ProjectStageConfig{
			Code:        project.ProjectStage,
			Name:        ResolveProjectStageLabel(ctx, project.ProjectStage),
			Description: "当前阶段配置已停用或已从后台移除，系统仍保留原阶段标识。",
		}
	}
	result.Next = nextEnabledStage(stages, project.ProjectStage)
	if result.Next == nil {
		result.CanAdvance = false
		if result.Current != nil && result.Current.Enabled {
			result.BlockedReason = "当前已是最后启用阶段，无法再推进。"
		} else {
			result.BlockedReason = "没有可进入的下一启用阶段，无法推进。"
		}
		return result, nil
	}
	result.CanAdvance = true
	fields, err := odm_model.ListProjectStageAdvanceFields(ctx, result.Next.ID)
	if err != nil {
		return nil, err
	}
	totals, err := odm_model.SumProjectOrders(ctx, []int64{project.ID})
	if err != nil {
		return nil, err
	}
	total := totals[project.ID]
	for _, field := range fields {
		meta, ok := projectStageFieldMeta(field.FieldKey)
		if !ok || !meta.Writable {
			continue
		}
		item := &ProjectAdvanceFieldInput{
			Key:        field.FieldKey,
			Label:      meta.Label,
			ValueType:  meta.ValueType,
			Required:   field.Required,
			HelpText:   strings.TrimSpace(field.HelpText),
			NumberUnit: meta.NumberUnit,
		}
		if item.HelpText == "" {
			item.HelpText = meta.HelpText
		}
		item.CurrentText = currentFieldDisplay(project, total, meta)
		result.Fields = append(result.Fields, item)
	}
	return result, nil
}

func currentFieldDisplay(project *odm_model.Project, total struct{ Count, Quantity, AmountFen int64 }, meta ProjectStageFieldMeta) string {
	switch meta.Key {
	case StageFieldTargetQuantity:
		return strconv.FormatInt(project.TargetQuantity, 10)
	case StageFieldTargetAmountFen:
		return strings.ReplaceAll(FormatFen(project.TargetAmountFen), ",", "")
	case StageFieldOrderQuantity:
		return strconv.FormatInt(total.Quantity, 10)
	case StageFieldOrderAmountFen:
		return strings.ReplaceAll(FormatFen(total.AmountFen), ",", "")
	case StageFieldCustomerConfirmed:
		if project.CustomerConfirmed {
			return "是"
		}
		return "否"
	default:
		return ""
	}
}

func parseStageBool(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "y", "on", "是":
		return true
	default:
		return false
	}
}

func parseConditionNumber(meta ProjectStageFieldMeta, raw string) (int64, error) {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, ",", ""))
	if raw == "" {
		return 0, fmt.Errorf("%s不能为空", meta.Label)
	}
	if meta.NumberUnit == "yuan" {
		return ParseYuanToFen(raw)
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%s须为整数", meta.Label)
	}
	return value, nil
}

func compareNumber(actual, expected int64, op string) bool {
	switch op {
	case StageOpEQ:
		return actual == expected
	case StageOpNE:
		return actual != expected
	case StageOpGT:
		return actual > expected
	case StageOpGTE:
		return actual >= expected
	case StageOpLT:
		return actual < expected
	case StageOpLTE:
		return actual <= expected
	default:
		return false
	}
}

func compareBool(actual, expected bool, op string) bool {
	switch op {
	case StageOpIs, StageOpEQ:
		return actual == expected
	case StageOpNot, StageOpNE:
		return actual != expected
	default:
		return false
	}
}

func validateConditionSpec(fieldKey, operator, value string) error {
	meta, ok := projectStageFieldMeta(fieldKey)
	if !ok {
		return fmt.Errorf("条件字段不在允许范围内")
	}
	switch meta.ValueType {
	case "number":
		if !containsString(numberOperators(), operator) {
			return fmt.Errorf("数字字段只支持等于、不等于、大于、大于等于、小于、小于等于")
		}
		if _, err := parseConditionNumber(meta, value); err != nil {
			return err
		}
	case "boolean":
		if !containsString(booleanOperators(), operator) && operator != StageOpEQ && operator != StageOpNE {
			return fmt.Errorf("布尔字段只支持是或否")
		}
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "1", "true", "yes", "y", "on", "是", "0", "false", "no", "n", "off", "否":
		default:
			return fmt.Errorf("布尔条件值无效")
		}
	default:
		return fmt.Errorf("本期只支持数字和布尔条件")
	}
	return nil
}

func validateAdvanceFieldSpec(fieldKey string) error {
	meta, ok := projectStageFieldMeta(fieldKey)
	if !ok {
		return fmt.Errorf("填写项字段不在允许范围内")
	}
	if !meta.Writable {
		return fmt.Errorf("%s是只读汇总字段，不能作为推进填写项", meta.Label)
	}
	return nil
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func projectFieldValues(project *odm_model.Project, total struct{ Count, Quantity, AmountFen int64 }) map[string]any {
	return map[string]any{
		StageFieldTargetQuantity:    project.TargetQuantity,
		StageFieldTargetAmountFen:   project.TargetAmountFen,
		StageFieldOrderQuantity:     total.Quantity,
		StageFieldOrderAmountFen:    total.AmountFen,
		StageFieldCustomerConfirmed: project.CustomerConfirmed,
	}
}

func evaluateConditions(conditions []*odm_model.ProjectStageCondition, values map[string]any) []string {
	unmet := make([]string, 0)
	for _, condition := range conditions {
		meta, ok := projectStageFieldMeta(condition.FieldKey)
		if !ok {
			unmet = append(unmet, "存在未知条件字段 "+condition.FieldKey)
			continue
		}
		label := meta.Label + " " + StageOperatorLabel(condition.Operator) + " " + formatStageConditionValue(meta, condition.Value)
		switch meta.ValueType {
		case "number":
			expected, err := parseConditionNumber(meta, condition.Value)
			if err != nil {
				unmet = append(unmet, label+"（条件配置无效）")
				continue
			}
			actual, _ := values[condition.FieldKey].(int64)
			if !compareNumber(actual, expected, condition.Operator) {
				unmet = append(unmet, label)
			}
		case "boolean":
			expected := parseStageBool(condition.Value)
			actual, _ := values[condition.FieldKey].(bool)
			if !compareBool(actual, expected, condition.Operator) {
				unmet = append(unmet, label)
			}
		default:
			unmet = append(unmet, label+"（不支持的条件类型）")
		}
	}
	return unmet
}

// SwitchProjectStage sets the explicitly selected enabled stage without
// reading or writing configured advance fields or conditions.
func SwitchProjectStage(ctx context.Context, doer *user_model.User, projectID int64, expectedCode, targetCode string) error {
	if doer == nil || doer.ID <= 0 || projectID <= 0 {
		return fmt.Errorf("机会点或操作人员无效")
	}
	if err := EnsureCanReadProject(ctx, doer, projectID); err != nil {
		return err
	}
	targetCode = strings.TrimSpace(targetCode)
	if targetCode == "" {
		return fmt.Errorf("请选择要切换到的阶段")
	}
	return db.WithTx(ctx, func(tx context.Context) error {
		// Use the same opportunity lock as owner changes so that a stale
		// request cannot retain permission after a handover.
		project, err := lockProjectTeamOpportunity(tx, projectID)
		if err != nil {
			return err
		}
		if project.OwnerID != doer.ID {
			return fmt.Errorf("仅机会点负责人可切换阶段")
		}
		if !project.IsApproved {
			return fmt.Errorf("机会点审批通过后才可切换阶段")
		}
		if err := EnsureBusinessWritable(tx, "project", projectID); err != nil {
			return err
		}
		if project.ProjectStage != expectedCode {
			return fmt.Errorf("机会点阶段已更新，请重新选择")
		}
		target, err := odm_model.GetProjectStageConfigByCode(tx, targetCode)
		if err != nil {
			return err
		}
		if !target.Enabled {
			return fmt.Errorf("所选阶段已停用")
		}
		if project.ProjectStage == target.Code {
			return fmt.Errorf("所选阶段已是当前阶段")
		}
		log := &odm_model.ProjectLifecycleLog{
			ProjectID: project.ID,
			FromStage: project.ProjectStage,
			ToStage:   target.Code,
			FromState: project.ProjectState,
			ToState:   project.ProjectState,
			ActorID:   doer.ID,
		}
		project.ProjectStage = target.Code
		project.StageUpdatedAt = time.Now()
		if err := odm_model.UpdateProjectStageOnly(tx, project); err != nil {
			return err
		}
		return odm_model.InsertProjectLifecycleLog(tx, log)
	})
}

// AdvanceProjectInput is the server-side payload for "推进项目".
type AdvanceProjectInput struct {
	ProjectID int64
	ActorID   int64
	Note      string
	Values    map[string]string
}

// AdvanceProjectStage updates writable fields, checks the next stage AND conditions, then writes the stage and log in one transaction.
func AdvanceProjectStage(ctx context.Context, input AdvanceProjectInput) error {
	if input.ActorID <= 0 {
		return fmt.Errorf("用户无效")
	}
	doer := &user_model.User{ID: input.ActorID}
	if err := EnsureCanReadProject(ctx, doer, input.ProjectID); err != nil {
		return err
	}
	return db.WithTx(ctx, func(tx context.Context) error {
		if _, err := db.GetEngine(tx).Exec("UPDATE odm_project SET project_name = project_name WHERE id = ?", input.ProjectID); err != nil {
			return err
		}
		project, err := odm_model.GetProjectByID(tx, input.ProjectID)
		if err != nil {
			return err
		}
		advance, err := GetProjectAdvanceContext(tx, project)
		if err != nil {
			return err
		}
		if !advance.CanAdvance || advance.Next == nil {
			if advance.BlockedReason != "" {
				return fmt.Errorf("%s", advance.BlockedReason)
			}
			return fmt.Errorf("当前机会点不能推进")
		}
		if !advance.Next.Enabled {
			return fmt.Errorf("下一阶段未启用")
		}
		submitted := input.Values
		if submitted == nil {
			submitted = map[string]string{}
		}
		for key := range submitted {
			meta, ok := projectStageFieldMeta(key)
			if !ok || !meta.Writable {
				return fmt.Errorf("不能把只读汇总或未知字段作为推进填写项")
			}
		}
		for _, field := range advance.Fields {
			raw := strings.TrimSpace(submitted[field.Key])
			if field.Required && raw == "" {
				return fmt.Errorf("%s为必填项", field.Label)
			}
			if raw == "" {
				continue
			}
			switch field.ValueType {
			case "number":
				value, err := parseConditionNumber(ProjectStageFieldMeta{Label: field.Label, NumberUnit: field.NumberUnit, ValueType: "number"}, raw)
				if err != nil {
					return err
				}
				if value < 0 {
					return fmt.Errorf("%s不能为负数", field.Label)
				}
				switch field.Key {
				case StageFieldTargetQuantity:
					project.TargetQuantity = value
				case StageFieldTargetAmountFen:
					project.TargetAmountFen = value
				default:
					return fmt.Errorf("不能把只读汇总字段手填成订单")
				}
			case "boolean":
				switch field.Key {
				case StageFieldCustomerConfirmed:
					project.CustomerConfirmed = parseStageBool(raw)
				default:
					return fmt.Errorf("不支持的布尔填写项")
				}
			default:
				return fmt.Errorf("%s类型不受支持", field.Label)
			}
		}
		if err := odm_model.UpdateProjectAdvanceFields(tx, project); err != nil {
			return err
		}
		totals, err := odm_model.SumProjectOrders(tx, []int64{project.ID})
		if err != nil {
			return err
		}
		conditions, err := odm_model.ListProjectStageConditions(tx, advance.Next.ID)
		if err != nil {
			return err
		}
		unmet := evaluateConditions(conditions, projectFieldValues(project, totals[project.ID]))
		if len(unmet) > 0 {
			return fmt.Errorf("不满足进入「%s」的达标条件：%s", advance.Next.Name, strings.Join(unmet, "；"))
		}
		log := &odm_model.ProjectLifecycleLog{
			ProjectID: project.ID,
			FromStage: project.ProjectStage,
			ToStage:   advance.Next.Code,
			FromState: project.ProjectState,
			ToState:   project.ProjectState,
			Note:      strings.TrimSpace(input.Note),
			ActorID:   input.ActorID,
		}
		project.ProjectStage = advance.Next.Code
		project.StageUpdatedAt = time.Now()
		if err := odm_model.UpdateProjectStageOnly(tx, project); err != nil {
			return err
		}
		return odm_model.InsertProjectLifecycleLog(tx, log)
	})
}

func ListProjectStageAdminItems(ctx context.Context) ([]*ProjectStageAdminItem, error) {
	stages, err := odm_model.ListProjectStageConfigs(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]*ProjectStageAdminItem, 0, len(stages))
	for _, stage := range stages {
		item, err := buildStageAdminItem(ctx, stage)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func buildStageAdminItem(ctx context.Context, stage *odm_model.ProjectStageConfig) (*ProjectStageAdminItem, error) {
	conditions, err := odm_model.ListProjectStageConditions(ctx, stage.ID)
	if err != nil {
		return nil, err
	}
	fields, err := odm_model.ListProjectStageAdvanceFields(ctx, stage.ID)
	if err != nil {
		return nil, err
	}
	count, err := odm_model.CountProjectsByStageCode(ctx, stage.Code)
	if err != nil {
		return nil, err
	}
	item := &ProjectStageAdminItem{ProjectStageConfig: stage, InUseCount: count, CanDelete: count == 0}
	for _, condition := range conditions {
		meta, _ := projectStageFieldMeta(condition.FieldKey)
		label := meta.Label
		if label == "" {
			label = condition.FieldKey
		}
		item.Conditions = append(item.Conditions, &ProjectStageConditionView{
			ProjectStageCondition: condition,
			FieldLabel:            label,
			OperatorLabel:         StageOperatorLabel(condition.Operator),
			ValueLabel:            formatStageConditionValue(meta, condition.Value),
		})
	}
	for _, field := range fields {
		meta, _ := projectStageFieldMeta(field.FieldKey)
		label := meta.Label
		if label == "" {
			label = field.FieldKey
		}
		item.Fields = append(item.Fields, &ProjectStageAdvanceFieldView{
			ProjectStageAdvanceField: field,
			FieldLabel:               label,
			ValueType:                meta.ValueType,
			Writable:                 meta.Writable,
		})
	}
	return item, nil
}

func SaveProjectStageConfig(ctx context.Context, id int64, code, name, description, status string, sortOrder int) error {
	name = strings.TrimSpace(name)
	code = strings.TrimSpace(code)
	description = strings.TrimSpace(description)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return fmt.Errorf("阶段名称须为 1 至 100 字")
	}
	if utf8.RuneCountInString(description) > 2000 {
		return fmt.Errorf("阶段描述过长")
	}
	enabled := status != "disabled"
	if id <= 0 {
		if code == "" || utf8.RuneCountInString(code) > 30 {
			return fmt.Errorf("阶段标识须为 1 至 30 个字符")
		}
		for _, ch := range code {
			if (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_' {
				continue
			}
			return fmt.Errorf("阶段标识仅可使用小写字母、数字和下划线")
		}
		if _, err := odm_model.GetProjectStageConfigByCode(ctx, code); err == nil {
			return fmt.Errorf("阶段标识已存在")
		}
		return odm_model.InsertProjectStageConfig(ctx, &odm_model.ProjectStageConfig{
			Code: code, Name: name, Description: description, SortOrder: sortOrder, Enabled: enabled,
		})
	}
	item, err := odm_model.GetProjectStageConfigByID(ctx, id)
	if err != nil {
		return err
	}
	item.Name = name
	item.Description = description
	item.SortOrder = sortOrder
	item.Enabled = enabled
	return odm_model.UpdateProjectStageConfig(ctx, item)
}

func DeleteProjectStageConfig(ctx context.Context, id int64) error {
	item, err := odm_model.GetProjectStageConfigByID(ctx, id)
	if err != nil {
		return err
	}
	count, err := odm_model.CountProjectsByStageCode(ctx, item.Code)
	if err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("已有机会点使用该阶段，不能删除，只能停用")
	}
	return odm_model.DeleteProjectStageConfig(ctx, id)
}

func AddProjectStageCondition(ctx context.Context, stageID int64, fieldKey, operator, value string) error {
	if _, err := odm_model.GetProjectStageConfigByID(ctx, stageID); err != nil {
		return err
	}
	fieldKey = strings.TrimSpace(fieldKey)
	operator = strings.TrimSpace(operator)
	value = strings.TrimSpace(value)
	if err := validateConditionSpec(fieldKey, operator, value); err != nil {
		return err
	}
	return odm_model.InsertProjectStageCondition(ctx, &odm_model.ProjectStageCondition{
		StageID: stageID, FieldKey: fieldKey, Operator: operator, Value: value,
	})
}

func RemoveProjectStageCondition(ctx context.Context, stageID, conditionID int64) error {
	if _, err := odm_model.GetProjectStageCondition(ctx, stageID, conditionID); err != nil {
		return err
	}
	return odm_model.DeleteProjectStageCondition(ctx, stageID, conditionID)
}

func AddProjectStageAdvanceField(ctx context.Context, stageID int64, fieldKey, helpText string, required bool, sortOrder int) error {
	if _, err := odm_model.GetProjectStageConfigByID(ctx, stageID); err != nil {
		return err
	}
	fieldKey = strings.TrimSpace(fieldKey)
	if err := validateAdvanceFieldSpec(fieldKey); err != nil {
		return err
	}
	if utf8.RuneCountInString(helpText) > 500 {
		return fmt.Errorf("填写说明过长")
	}
	existing, err := odm_model.ListProjectStageAdvanceFields(ctx, stageID)
	if err != nil {
		return err
	}
	for _, item := range existing {
		if item.FieldKey == fieldKey {
			return fmt.Errorf("该填写项已存在")
		}
	}
	return odm_model.InsertProjectStageAdvanceField(ctx, &odm_model.ProjectStageAdvanceField{
		StageID: stageID, FieldKey: fieldKey, Required: required, HelpText: strings.TrimSpace(helpText), SortOrder: sortOrder,
	})
}

func RemoveProjectStageAdvanceField(ctx context.Context, stageID, fieldID int64) error {
	if _, err := odm_model.GetProjectStageAdvanceField(ctx, stageID, fieldID); err != nil {
		return err
	}
	return odm_model.DeleteProjectStageAdvanceField(ctx, stageID, fieldID)
}

func ProjectStageLabelMap(ctx context.Context) map[string]string {
	return loadStageLabelMap(ctx)
}
