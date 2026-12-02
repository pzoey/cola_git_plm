// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
)

// ObjectColumn is the field definition of one business object column. The
// source registry below declares it next to the business objects; the startup
// sync writes it into odm_business_object_column and the runtime reads the
// cache built from that table.
type ObjectColumn struct {
	ObjectCode string
	Key        string // column name of the object's table, or field key
	Label      string
	FieldType  string // odm_model.ColumnField*
	// Options is empty, a JSON list of {"value","label"} or "source:<code>".
	Options    string
	Nullable   bool
	Filterable bool
	Sortable   bool
	// SchemaRef marks the common fields of the Schema field catalog.
	SchemaRef bool
	SortOrder int
}

// Column flags of the source declarations.
const (
	colFilter = 1 << iota
	colSort
	colNull
	colSchema
)

var (
	objectColumnDefinitions = map[string][]*ObjectColumn{}
	objectColumnErrors      []error
	columnOptionSources     = map[string]func(ctx context.Context) []SchemaOption{}
	objectColumnCache       atomic.Pointer[map[string][]*ObjectColumn]
)

// objCol declares one column. options is optional: a JSON list built by
// jsonColumnOptions or "source:<code>" naming a registered option source.
func objCol(key, label, fieldType string, flags int, options ...string) *ObjectColumn {
	col := &ObjectColumn{
		Key: key, Label: label, FieldType: fieldType,
		Filterable: flags&colFilter != 0, Sortable: flags&colSort != 0,
		Nullable: flags&colNull != 0, SchemaRef: flags&colSchema != 0,
	}
	if len(options) > 0 {
		col.Options = options[0]
	}
	return col
}

func optionSource(code string) string { return odm_model.ColumnOptionSourcePrefix + code }

func jsonColumnOptions(options ...SchemaOption) string {
	data, _ := json.Marshal(options)
	return string(data)
}

// RegisterObjectColumns declares the columns of one registered business
// object. Declaration order is the sort order.
func RegisterObjectColumns(objectCode string, cols ...*ObjectColumn) {
	objectCode = strings.TrimSpace(objectCode)
	if _, ok := objectColumnDefinitions[objectCode]; ok {
		objectColumnErrors = append(objectColumnErrors, fmt.Errorf("业务对象 %s 的字段重复登记", objectCode))
		return
	}
	seen := map[string]bool{}
	for i, col := range cols {
		col.ObjectCode = objectCode
		col.SortOrder = (i + 1) * 10
		switch {
		case col.Key == "" || seen[col.Key]:
			objectColumnErrors = append(objectColumnErrors, fmt.Errorf("业务对象 %s 的字段 %q 为空或重复", objectCode, col.Key))
		case !odm_model.IsValidColumnFieldType(col.FieldType):
			objectColumnErrors = append(objectColumnErrors, fmt.Errorf("业务对象 %s 的字段 %s 类型 %q 不正确", objectCode, col.Key, col.FieldType))
		case col.SchemaRef && col.FieldType == odm_model.ColumnFieldUser:
			objectColumnErrors = append(objectColumnErrors, fmt.Errorf("业务对象 %s 的人员字段 %s 不能进入 Schema 字段目录", objectCode, col.Key))
		}
		seen[col.Key] = true
	}
	objectColumnDefinitions[objectCode] = cols
}

// RegisterColumnOptionSource names an existing label function or dictionary
// so a column can point at it with "source:<code>".
func RegisterColumnOptionSource(code string, load func(ctx context.Context) []SchemaOption) {
	columnOptionSources[code] = load
}

// ValidateObjectColumnRegistry checks the declarations against the business
// object registry and the option sources.
func ValidateObjectColumnRegistry() error {
	errs := append([]error(nil), objectColumnErrors...)
	for code, cols := range objectColumnDefinitions {
		if _, ok := BusinessObjectDefinitionByCode(code); !ok {
			errs = append(errs, fmt.Errorf("字段登记引用了未注册的业务对象 %s", code))
		}
		for _, col := range cols {
			if source, ok := strings.CutPrefix(col.Options, odm_model.ColumnOptionSourcePrefix); ok {
				if columnOptionSources[source] == nil {
					errs = append(errs, fmt.Errorf("业务对象 %s 的字段 %s 引用了未登记的选项来源 %s", code, col.Key, source))
				}
			} else if col.Options != "" {
				var list []SchemaOption
				if err := json.Unmarshal([]byte(col.Options), &list); err != nil {
					errs = append(errs, fmt.Errorf("业务对象 %s 的字段 %s 选项不是合法 JSON", code, col.Key))
				}
			}
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return fmt.Errorf("业务对象字段登记有误: %w", errors.Join(errs...))
}

// SyncBusinessObjectColumns mirrors the column declarations into
// odm_business_object_column and reloads the runtime cache. Rows the source
// no longer declares are disabled, never deleted.
func SyncBusinessObjectColumns(ctx context.Context) error {
	if err := ValidateObjectColumnRegistry(); err != nil {
		return err
	}
	created, updated := 0, 0
	err := db.WithTx(ctx, func(ctx context.Context) error {
		engine := db.GetEngine(ctx)
		existing := make([]*odm_model.BusinessObjectColumn, 0, 256)
		if err := engine.Find(&existing); err != nil {
			return fmt.Errorf("读取业务对象字段失败: %w", err)
		}
		byKey := make(map[string]*odm_model.BusinessObjectColumn, len(existing))
		for _, row := range existing {
			byKey[row.BusinessObjectCode+"\x00"+row.ColumnKey] = row
		}
		declared := map[string]bool{}
		for _, code := range sortedObjectColumnCodes() {
			for _, col := range objectColumnDefinitions[code] {
				k := code + "\x00" + col.Key
				declared[k] = true
				want := &odm_model.BusinessObjectColumn{
					BusinessObjectCode: code, ColumnKey: col.Key, Label: col.Label, FieldType: col.FieldType,
					Options: col.Options, Nullable: col.Nullable, Filterable: col.Filterable, Sortable: col.Sortable,
					SchemaRef: col.SchemaRef, SortOrder: col.SortOrder, Enabled: true,
				}
				row := byKey[k]
				if row == nil {
					if _, err := engine.Insert(want); err != nil {
						return fmt.Errorf("新增业务对象字段 %s.%s 失败: %w", code, col.Key, err)
					}
					created++
					continue
				}
				if row.Label == want.Label && row.FieldType == want.FieldType && row.Options == want.Options &&
					row.Nullable == want.Nullable && row.Filterable == want.Filterable && row.Sortable == want.Sortable &&
					row.SchemaRef == want.SchemaRef && row.SortOrder == want.SortOrder && row.Enabled {
					continue
				}
				want.UpdatedAt = time.Now()
				if _, err := engine.ID(row.ID).Cols("label", "field_type", "options", "nullable", "filterable",
					"sortable", "schema_ref", "sort_order", "enabled", "updated_at").Update(want); err != nil {
					return fmt.Errorf("更新业务对象字段 %s.%s 失败: %w", code, col.Key, err)
				}
				updated++
			}
		}
		for k, row := range byKey {
			if declared[k] || !row.Enabled {
				continue
			}
			if _, err := engine.ID(row.ID).Cols("enabled", "updated_at").
				Update(&odm_model.BusinessObjectColumn{Enabled: false, UpdatedAt: time.Now()}); err != nil {
				return fmt.Errorf("停用业务对象字段 %s.%s 失败: %w", row.BusinessObjectCode, row.ColumnKey, err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := ReloadObjectColumnCache(ctx); err != nil {
		return err
	}
	log.Info("Business object columns synced: created=%d updated=%d", created, updated)
	return nil
}

// ReloadObjectColumnCache rebuilds the runtime cache from the table.
func ReloadObjectColumnCache(ctx context.Context) error {
	rows, err := odm_model.ListEnabledBusinessObjectColumns(ctx)
	if err != nil {
		return fmt.Errorf("读取业务对象字段失败: %w", err)
	}
	cache := make(map[string][]*ObjectColumn, 32)
	for _, row := range rows {
		cache[row.BusinessObjectCode] = append(cache[row.BusinessObjectCode], &ObjectColumn{
			ObjectCode: row.BusinessObjectCode, Key: row.ColumnKey, Label: row.Label, FieldType: row.FieldType,
			Options: row.Options, Nullable: row.Nullable, Filterable: row.Filterable, Sortable: row.Sortable,
			SchemaRef: row.SchemaRef, SortOrder: row.SortOrder,
		})
	}
	objectColumnCache.Store(&cache)
	return nil
}

func sortedObjectColumnCodes() []string {
	codes := make([]string, 0, len(objectColumnDefinitions))
	for code := range objectColumnDefinitions {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return codes
}

// ObjectColumns returns the columns of one business object. Before the
// startup sync has loaded the table (unit tests, install) it falls back to
// the source declarations, which are what the sync writes anyway.
func ObjectColumns(objectCode string) []*ObjectColumn {
	if cache := objectColumnCache.Load(); cache != nil {
		return (*cache)[objectCode]
	}
	return objectColumnDefinitions[objectCode]
}

// ObjectColumnByKey returns one column, or nil.
func ObjectColumnByKey(objectCode, key string) *ObjectColumn {
	for _, col := range ObjectColumns(objectCode) {
		if col.Key == key {
			return col
		}
	}
	return nil
}

// OptionList resolves the column's options: the literal JSON list or the
// registered source.
func (c *ObjectColumn) OptionList(ctx context.Context) []SchemaOption {
	if c == nil || c.Options == "" {
		return nil
	}
	if source, ok := strings.CutPrefix(c.Options, odm_model.ColumnOptionSourcePrefix); ok {
		if load := columnOptionSources[source]; load != nil {
			return load(ctx)
		}
		return nil
	}
	var list []SchemaOption
	if err := json.Unmarshal([]byte(c.Options), &list); err != nil {
		return nil
	}
	return list
}

// SchemaControlForColumnType maps a column field type to the Schema control
// whose operators it uses. user has no Schema control and returns "".
func SchemaControlForColumnType(fieldType string) string {
	switch fieldType {
	case odm_model.ColumnFieldText:
		return SchemaControlText
	case odm_model.ColumnFieldTextarea:
		return SchemaControlTextarea
	case odm_model.ColumnFieldEnum:
		return SchemaControlSelect
	case odm_model.ColumnFieldMultiEnum:
		return SchemaControlMultiSelect
	case odm_model.ColumnFieldNumber:
		return SchemaControlNumber
	case odm_model.ColumnFieldBool:
		return SchemaControlBoolean
	case odm_model.ColumnFieldDate:
		return SchemaControlDate
	case odm_model.ColumnFieldDatetime:
		return SchemaControlDatetime
	}
	return ""
}

func labelOptions(values []string, label func(string) string) []SchemaOption {
	options := make([]SchemaOption, 0, len(values))
	for _, value := range values {
		options = append(options, SchemaOption{Value: value, Label: label(value)})
	}
	return options
}

func init() {
	RegisterColumnOptionSource("enabled_status", func(context.Context) []SchemaOption {
		return []SchemaOption{{Value: "enabled", Label: "启用"}, {Value: "disabled", Label: "停用"}}
	})
	RegisterColumnOptionSource("lead_status", func(context.Context) []SchemaOption {
		return labelOptions([]string{
			odm_model.LeadStatusOpen, odm_model.LeadStatusInProgress, odm_model.LeadStatusWon,
			odm_model.LeadStatusLost, odm_model.LeadStatusCancelled,
		}, odm_model.LeadStatusLabel)
	})
	RegisterColumnOptionSource("requirement_source", func(context.Context) []SchemaOption {
		return labelOptions([]string{
			odm_model.RequirementSourceManual, odm_model.RequirementSourceMail, odm_model.RequirementSourcePhone,
			odm_model.RequirementSourceVisit, odm_model.RequirementSourceExhibition, odm_model.RequirementSourceOther,
		}, odm_model.RequirementSourceLabel)
	})
	RegisterColumnOptionSource("requirement_priority", func(context.Context) []SchemaOption {
		return labelOptions(odm_model.RequirementPriorities, odm_model.RequirementPriorityLabel)
	})
	RegisterColumnOptionSource("task_status", func(context.Context) []SchemaOption {
		return labelOptions([]string{
			odm_model.ProjectTaskStatusPlanned, odm_model.ProjectTaskStatusPending, odm_model.ProjectTaskStatusInProgress,
			odm_model.ProjectTaskStatusCompleted, odm_model.ProjectTaskStatusRejected, odm_model.ProjectTaskStatusCancelled,
		}, projectTaskStatusLabel)
	})
	RegisterColumnOptionSource("task_type", func(ctx context.Context) []SchemaOption {
		items, err := odm_model.ListTaskTypes(ctx)
		if err != nil {
			return nil
		}
		options := make([]SchemaOption, 0, len(items))
		for _, item := range items {
			options = append(options, SchemaOption{Value: item.Code, Label: item.Name})
		}
		return options
	})
	RegisterColumnOptionSource("material_inquiry_status", func(context.Context) []SchemaOption {
		return labelOptions([]string{odm_model.MaterialInquiryPending, odm_model.MaterialInquiryProcessing, odm_model.MaterialInquiryCompleted},
			odm_model.MaterialInquiryStatusLabel)
	})
	RegisterColumnOptionSource("project_status", func(context.Context) []SchemaOption {
		return labelOptions([]string{
			odm_model.ProjectStatusPendingFollowup, odm_model.ProjectStatusNotStarted, odm_model.ProjectStatusInProgress,
			odm_model.ProjectStatusCompleted, odm_model.ProjectStatusCancelled,
		}, ProjectStatusLabel)
	})
	RegisterColumnOptionSource("project_state", func(context.Context) []SchemaOption {
		return labelOptions([]string{
			odm_model.ProjectStateActive, odm_model.ProjectStatePaused, odm_model.ProjectStateTerminated,
			odm_model.ProjectStateLost, odm_model.ProjectStateCompleted,
		}, func(v string) string { return projectStateLabels[v] })
	})
	RegisterColumnOptionSource("project_stage", func(ctx context.Context) []SchemaOption {
		// Stage names are maintained in the stage configuration.
		items, err := odm_model.ListProjectStageConfigs(ctx)
		if err != nil || len(items) == 0 {
			return labelOptions([]string{
				odm_model.ProjectStageDemand, odm_model.ProjectStageAssessment, odm_model.ProjectStageIntention,
				odm_model.ProjectStagePrototyping, odm_model.ProjectStageOrdering, odm_model.ProjectStageDelivery,
				odm_model.ProjectStageCollection, odm_model.ProjectStageClosed,
			}, func(v string) string { return projectStageLabels[v] })
		}
		options := make([]SchemaOption, 0, len(items))
		for _, item := range items {
			options = append(options, SchemaOption{Value: item.Code, Label: item.Name})
		}
		return options
	})
	RegisterColumnOptionSource("order_status", func(context.Context) []SchemaOption {
		return labelOptions([]string{
			odm_model.ProjectOrderStatusDraft, odm_model.ProjectOrderStatusConfirmed,
			odm_model.ProjectOrderStatusDelivered, odm_model.ProjectOrderStatusCancelled,
		}, func(v string) string { return projectOrderStatusLabels[v] })
	})
	RegisterColumnOptionSource("brand_positioning", func(context.Context) []SchemaOption {
		return labelOptions(odm_model.BrandPositionings, func(v string) string { return v })
	})
	RegisterColumnOptionSource("category_type", func(context.Context) []SchemaOption {
		return []SchemaOption{{Value: odm_model.CategoryTypeProduct, Label: "产品"}, {Value: odm_model.CategoryTypeMaterial, Label: "物料"}}
	})
	categorySource := func(categoryType string) func(ctx context.Context) []SchemaOption {
		return func(ctx context.Context) []SchemaOption {
			items, err := ListEnabledCategories(ctx)
			if err != nil {
				return nil
			}
			options := make([]SchemaOption, 0, len(items))
			for _, item := range items {
				if item.CategoryType == categoryType {
					options = append(options, SchemaOption{Value: fmt.Sprint(item.ID), Label: item.Name})
				}
			}
			return options
		}
	}
	RegisterColumnOptionSource("material_category", categorySource(odm_model.CategoryTypeMaterial))
	RegisterColumnOptionSource("product_category", categorySource(odm_model.CategoryTypeProduct))
	RegisterColumnOptionSource("attribute_data_type", func(context.Context) []SchemaOption {
		return []SchemaOption{
			{Value: "text", Label: "单行文本"}, {Value: "textarea", Label: "多行文本"}, {Value: "number", Label: "数字"},
			{Value: "date", Label: "日期"}, {Value: "datetime", Label: "日期时间"}, {Value: "boolean", Label: "是/否"},
			{Value: "select", Label: "单选"}, {Value: "multi_select", Label: "多选"}, {Value: "url", Label: "链接"},
		}
	})
}

// ColumnUserOptions lists the individual accounts a user column filter can
// pick, active ones first; resigned owners still own rows, so inactive
// accounts are listed too, after the active ones.
func ColumnUserOptions(ctx context.Context) []SchemaOption {
	users := make([]*user_model.User, 0, 256)
	if err := db.GetEngine(ctx).Where("type = ?", user_model.UserTypeIndividual).
		Desc("is_active").Asc("name").Limit(1000).Find(&users); err != nil {
		return nil
	}
	options := make([]SchemaOption, 0, len(users))
	for _, u := range users {
		options = append(options, SchemaOption{Value: fmt.Sprint(u.ID), Label: u.GetDisplayName()})
	}
	return options
}

// 字段登记与业务对象登记一一对应（编码同 business_object_registry.go）。
// colSchema 标出 Schema 字段目录里的公共字段，顺序即目录顺序。
func init() {
	enabled := optionSource("enabled_status")

	RegisterObjectColumns("customer",
		objCol("customer_code", "客户编码", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("customer_name", "客户名称", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("country", "国家 / 地区", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("address", "地址", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("customer_type", "客户类型", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("cooperation_status", "合作状态", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("market", "市场", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("scale", "规模", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("owner_id", "负责人", odm_model.ColumnFieldUser, colFilter),
		objCol("status", "状态", odm_model.ColumnFieldEnum, colFilter, enabled),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort),
		objCol("updated_at", "最近更新", odm_model.ColumnFieldDatetime, colFilter|colSort),
	)

	RegisterObjectColumns("brand",
		objCol("brand_name", "品牌名称", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("description", "品牌说明", odm_model.ColumnFieldTextarea, colFilter|colNull),
		objCol("positioning", "品牌定位", odm_model.ColumnFieldEnum, colFilter|colNull, optionSource("brand_positioning")),
		objCol("status", "状态", odm_model.ColumnFieldEnum, colFilter, enabled),
		objCol("created_by", "创建人", odm_model.ColumnFieldUser, colFilter),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort),
		objCol("updated_at", "最近更新", odm_model.ColumnFieldDatetime, colFilter|colSort),
	)

	RegisterObjectColumns("lead",
		objCol("lead_code", "线索编号", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("name", "线索名称", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("product_category", "产品品类", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("expected_amount_fen", "预计金额", odm_model.ColumnFieldNumber, colFilter|colSort),
		objCol("conversion_rate", "转化概率", odm_model.ColumnFieldNumber, colFilter|colSort),
		objCol("status", "状态", odm_model.ColumnFieldEnum, colFilter, optionSource("lead_status")),
		objCol("owner_id", "负责人", odm_model.ColumnFieldUser, colFilter),
		objCol("created_by", "创建人", odm_model.ColumnFieldUser, colFilter),
		objCol("expected_close_at", "预计成交日期", odm_model.ColumnFieldDate, colFilter|colSort|colNull),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort),
		objCol("updated_at", "最近更新", odm_model.ColumnFieldDatetime, colFilter|colSort),
	)

	RegisterObjectColumns("project",
		objCol("project_code", "机会点编号", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("project_name", "机会点名称", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("customer_name", "客户", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("product_categories", "产品品类", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("owner_id", "负责人", odm_model.ColumnFieldUser, colFilter),
		objCol("project_status", "状态", odm_model.ColumnFieldEnum, colFilter, optionSource("project_status")),
		objCol("project_stage", "阶段", odm_model.ColumnFieldEnum, colFilter, optionSource("project_stage")),
		objCol("project_state", "推进状态", odm_model.ColumnFieldEnum, colFilter, optionSource("project_state")),
		objCol("target_quantity", "目标数量", odm_model.ColumnFieldNumber, colFilter|colSort),
		objCol("target_amount_fen", "目标金额", odm_model.ColumnFieldNumber, colFilter|colSort),
		objCol("kickoff_at", "启动日期", odm_model.ColumnFieldDate, colFilter|colSort|colNull),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort),
		objCol("updated_at", "最近更新", odm_model.ColumnFieldDatetime, colFilter|colSort),
	)

	RegisterObjectColumns("requirement",
		objCol("title", "工作事项标题", odm_model.ColumnFieldText, colFilter|colSort|colSchema),
		objCol("status", "工作事项状态", odm_model.ColumnFieldEnum, colFilter|colSchema, jsonColumnOptions(
			SchemaOption{Value: odm_model.RequirementStatusOpen, Label: "待跟进"},
			SchemaOption{Value: odm_model.RequirementStatusActive, Label: "处理中"},
			SchemaOption{Value: odm_model.RequirementStatusClosed, Label: "已关闭"},
		)),
		objCol("source_type", "工作事项来源", odm_model.ColumnFieldEnum, colFilter|colSchema, optionSource("requirement_source")),
		objCol("priority", "优先级", odm_model.ColumnFieldEnum, colFilter|colSchema, optionSource("requirement_priority")),
		objCol("expected_completion_at", "期望完成日期", odm_model.ColumnFieldDate, colFilter|colSort|colNull|colSchema),
		objCol("expected_result", "预期结果", odm_model.ColumnFieldTextarea, colFilter|colNull|colSchema),
		objCol("acceptance_criteria", "验收标准", odm_model.ColumnFieldTextarea, colFilter|colNull|colSchema),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort|colSchema),
		objCol("requirement_code", "工作事项编号", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("owner_id", "负责人", odm_model.ColumnFieldUser, colFilter),
		objCol("updated_at", "最近更新", odm_model.ColumnFieldDatetime, colFilter|colSort),
	)

	// Schema 的对象类型 task 对应业务对象 project_task（见 schemaObjectBusinessCodes）。
	RegisterObjectColumns("project_task",
		objCol("task_title", "任务标题", odm_model.ColumnFieldText, colFilter|colSort|colSchema),
		objCol("task_status", "任务状态", odm_model.ColumnFieldEnum, colFilter|colSchema, optionSource("task_status")),
		objCol("work_goal", "工作目标", odm_model.ColumnFieldTextarea, colFilter|colNull|colSchema),
		objCol("acceptance_criteria", "完成标准", odm_model.ColumnFieldTextarea, colFilter|colNull|colSchema),
		objCol("result_text", "执行结果", odm_model.ColumnFieldTextarea, colFilter|colNull|colSchema),
		objCol("due_at", "截止时间", odm_model.ColumnFieldDatetime, colFilter|colSort|colNull|colSchema),
		objCol("task_code", "任务编号", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("task_type", "任务分类", odm_model.ColumnFieldEnum, colFilter, optionSource("task_type")),
		objCol("assignee_id", "处理人", odm_model.ColumnFieldUser, colFilter|colNull),
		objCol("initiator_id", "发起人", odm_model.ColumnFieldUser, colFilter),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort),
		objCol("updated_at", "最近更新", odm_model.ColumnFieldDatetime, colFilter|colSort),
	)

	RegisterObjectColumns("project_order",
		objCol("order_code", "订单编号", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("order_name", "订单名称", odm_model.ColumnFieldText, colFilter|colSort|colNull),
		objCol("customer_name", "客户", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("customer_po", "客户 PO", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("currency", "币种", odm_model.ColumnFieldText, colFilter),
		objCol("quantity", "数量", odm_model.ColumnFieldNumber, colFilter|colSort),
		objCol("amount_fen", "金额", odm_model.ColumnFieldNumber, colFilter|colSort),
		objCol("order_status", "状态", odm_model.ColumnFieldEnum, colFilter, optionSource("order_status")),
		objCol("ordered_at", "下单日期", odm_model.ColumnFieldDate, colFilter|colSort|colNull),
		objCol("payment_terms", "付款条件", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("shipping_method", "运输方式", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("remark", "备注", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort),
	)

	RegisterObjectColumns("product",
		objCol("product_code", "产品编码", odm_model.ColumnFieldText, colFilter|colSort|colSchema),
		objCol("product_name", "产品名称", odm_model.ColumnFieldText, colFilter|colSort|colSchema),
		objCol("description", "产品说明", odm_model.ColumnFieldTextarea, colFilter|colNull|colSchema),
		objCol("product_status", "产品状态", odm_model.ColumnFieldEnum, colFilter|colSchema, jsonColumnOptions(
			SchemaOption{Value: "development", Label: "开发中"},
			SchemaOption{Value: "published", Label: "已发布"},
			SchemaOption{Value: "discontinued", Label: "已停产"},
		)),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort|colSchema),
		objCol("category_id", "产品分类", odm_model.ColumnFieldEnum, colFilter, optionSource("product_category")),
		objCol("created_by", "创建人", odm_model.ColumnFieldUser, colFilter),
		objCol("updated_at", "最近更新", odm_model.ColumnFieldDatetime, colFilter|colSort),
	)

	RegisterObjectColumns("product_version",
		objCol("version_code", "版本编码", odm_model.ColumnFieldText, colFilter|colSort|colSchema),
		objCol("version_name", "版本名称", odm_model.ColumnFieldText, colFilter|colSort|colNull|colSchema),
		objCol("description", "版本说明", odm_model.ColumnFieldTextarea, colFilter|colNull|colSchema),
		objCol("branch_name", "配置分支", odm_model.ColumnFieldText, colFilter|colNull|colSchema),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort|colSchema),
	)

	RegisterObjectColumns("material",
		objCol("material_code", "物料编码", odm_model.ColumnFieldText, colFilter|colSort|colSchema),
		objCol("material_name", "物料名称", odm_model.ColumnFieldText, colFilter|colSort|colSchema),
		objCol("specification", "规格", odm_model.ColumnFieldText, colFilter|colNull|colSchema),
		objCol("model", "型号", odm_model.ColumnFieldText, colFilter|colNull|colSchema),
		objCol("unit", "单位", odm_model.ColumnFieldText, colFilter|colSchema),
		objCol("brand", "品牌", odm_model.ColumnFieldText, colFilter|colNull|colSchema),
		objCol("manufacturer", "制造商", odm_model.ColumnFieldText, colFilter|colNull|colSchema),
		objCol("status", "物料状态", odm_model.ColumnFieldEnum, colFilter|colSchema, enabled),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort|colSchema),
		objCol("category_id", "分类", odm_model.ColumnFieldEnum, colFilter, optionSource("material_category")),
		objCol("inquiry_status", "询价状态", odm_model.ColumnFieldEnum, colFilter, optionSource("material_inquiry_status")),
		objCol("purchase_price", "采购价", odm_model.ColumnFieldNumber, colFilter|colSort),
		objCol("updated_at", "最近更新", odm_model.ColumnFieldDatetime, colFilter|colSort),
	)

	RegisterObjectColumns("supplier",
		objCol("supplier_code", "供应商编码", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("supplier_name", "供应商名称", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("status", "状态", odm_model.ColumnFieldEnum, colFilter, enabled),
		objCol("remark", "备注", odm_model.ColumnFieldTextarea, colFilter|colNull),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort),
		objCol("updated_at", "最近更新", odm_model.ColumnFieldDatetime, colFilter|colSort),
	)

	RegisterObjectColumns("category",
		objCol("code", "分类编码", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("name", "分类名称", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("category_type", "分类类型", odm_model.ColumnFieldEnum, colFilter, optionSource("category_type")),
		objCol("description", "说明", odm_model.ColumnFieldTextarea, colFilter|colNull),
		objCol("status", "状态", odm_model.ColumnFieldEnum, colFilter, enabled),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort),
		objCol("updated_at", "最近更新", odm_model.ColumnFieldDatetime, colFilter|colSort),
	)

	RegisterObjectColumns("attribute",
		objCol("attribute_code", "属性编码", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("attribute_name", "属性名称", odm_model.ColumnFieldText, colFilter|colSort),
		objCol("data_type", "数据类型", odm_model.ColumnFieldEnum, colFilter, optionSource("attribute_data_type")),
		objCol("unit", "单位", odm_model.ColumnFieldText, colFilter|colNull),
		objCol("description", "说明", odm_model.ColumnFieldTextarea, colFilter|colNull),
		objCol("status", "状态", odm_model.ColumnFieldEnum, colFilter, enabled),
		objCol("created_at", "创建时间", odm_model.ColumnFieldDatetime, colFilter|colSort),
		objCol("updated_at", "最近更新", odm_model.ColumnFieldDatetime, colFilter|colSort),
	)
}
