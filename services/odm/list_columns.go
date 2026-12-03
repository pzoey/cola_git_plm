// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"

	"xorm.io/builder"
)

// ListColumn is one column of a common list page. The same definition drives
// the table header, the personal column preference and the Excel export, so
// a column hidden by permission never reaches the page or the file.
type ListColumn struct {
	Key     string
	Label   string
	Default bool   // shown when the user has no preference
	Fixed   bool   // always shown first, can not be hidden or moved
	Perm    string // button permission needed to see the column, empty = none
	// ExportAlso names a column exported right after this one when hidden.
	ExportAlso string
	Text       func(row any) string

	// Field is the column_key of the list's business object in
	// odm_business_object_column. Type, options, nullable, filterable and
	// sortable come from that definition; the header keeps Label.
	Field string
	// Filter builds the condition of a related, computed or subquery column
	// that has no plain field. FilterType names its panel type (a column
	// field type) and FilterOptions lists the choices of an enum panel.
	Filter                    func(f *ListFilter) builder.Cond
	FilterType                string
	FilterOptions             func(ctx context.Context) []SchemaOption
	IncludeLegacyOptionLabels bool
	// SortExpression is an SQL expression built from trusted column metadata.
	SortExpression string
	// Scale multiplies number filter input before comparing, e.g. 100 for an
	// amount entered in yuan and stored in fen.
	Scale float64
}

// ListColumnChoice is one line of the column settings form.
type ListColumnChoice struct {
	*ListColumn
	Visible bool
	Pos     int
}

// ListColumns is the resolved column set of one list for one user.
type ListColumns struct {
	Code    string
	Visible []*ListColumn
	Choices []*ListColumnChoice
	shown   map[string]bool
}

// Show reports whether the column is visible; templates use it for columns
// that are not rendered in a range.
func (c *ListColumns) Show(key string) bool { return c != nil && c.shown[key] }

var (
	listColumnRegistry = map[string][]*ListColumn{}
	listObjectCodes    = map[string]string{}
)

// RegisterListColumns declares the columns of a list page and the business
// object whose field definitions the columns reference.
func RegisterListColumns(code, objectCode string, cols ...*ListColumn) {
	listColumnRegistry[code] = cols
	listObjectCodes[code] = objectCode
}

// ListObjectCode returns the business object of a list page.
func ListObjectCode(code string) string { return listObjectCodes[code] }

// AllowedListColumns returns the columns of a list the caller may see,
// whether or not the personal preference shows them.
func AllowedListColumns(code string, hasPerm func(string) bool, extra ...*ListColumn) []*ListColumn {
	allowed := make([]*ListColumn, 0, len(listColumnRegistry[code])+len(extra))
	for _, col := range slices.Concat(listColumnRegistry[code], extra) {
		if col.Perm != "" && (hasPerm == nil || !hasPerm(col.Perm)) {
			continue
		}
		allowed = append(allowed, col)
	}
	return allowed
}

// ListColumnsDefined reports whether the list code has column definitions.
func ListColumnsDefined(code string) bool {
	_, ok := listColumnRegistry[code]
	return ok
}

// ListColumnSettingKey is the user_setting key of a list's column preference.
// The preference is a personal display setting, not a permission.
func ListColumnSettingKey(code string) string {
	return "odm.list." + code + ".columns"
}

// ResolveListColumns applies column permissions and the user's preference
// (an ordered, comma separated key list) to the list's column definitions.
func ResolveListColumns(ctx context.Context, doer *user_model.User, code string, hasPerm func(string) bool, extra ...*ListColumn) *ListColumns {
	allowed := AllowedListColumns(code, hasPerm, extra...)

	var pref []string
	if doer != nil {
		if raw, err := user_model.GetUserSetting(ctx, doer.ID, ListColumnSettingKey(code)); err == nil && raw != "" {
			pref = strings.Split(raw, ",")
		}
	}

	res := &ListColumns{Code: code, shown: map[string]bool{}}
	byKey := map[string]*ListColumn{}
	for _, col := range allowed {
		byKey[col.Key] = col
		if col.Fixed {
			res.Visible = append(res.Visible, col)
			res.shown[col.Key] = true
		}
	}
	if len(pref) > 0 {
		for _, key := range pref {
			col := byKey[strings.TrimSpace(key)]
			if col == nil || col.Fixed || res.shown[col.Key] {
				continue
			}
			res.Visible = append(res.Visible, col)
			res.shown[col.Key] = true
		}
	} else {
		for _, col := range allowed {
			if col.Default && !col.Fixed {
				res.Visible = append(res.Visible, col)
				res.shown[col.Key] = true
			}
		}
	}

	// Settings form: visible columns in their order, then the hidden ones.
	pos := 0
	for _, col := range res.Visible {
		pos++
		res.Choices = append(res.Choices, &ListColumnChoice{ListColumn: col, Visible: true, Pos: pos})
	}
	for _, col := range allowed {
		if !res.shown[col.Key] {
			pos++
			res.Choices = append(res.Choices, &ListColumnChoice{ListColumn: col, Pos: pos})
		}
	}
	return res
}

// SaveListColumnPreference stores the visible keys in order. Unknown keys are
// dropped; an empty list or reset removes the preference.
func SaveListColumnPreference(ctx context.Context, doer *user_model.User, code string, keys []string, extra ...*ListColumn) error {
	known := map[string]bool{}
	for _, col := range slices.Concat(listColumnRegistry[code], extra) {
		if !col.Fixed {
			known[col.Key] = true
		}
	}
	clean := make([]string, 0, len(keys))
	seen := map[string]bool{}
	for _, key := range keys {
		if known[key] && !seen[key] {
			clean = append(clean, key)
			seen[key] = true
		}
	}
	if len(clean) == 0 {
		return user_model.DeleteUserSetting(ctx, doer.ID, ListColumnSettingKey(code))
	}
	return user_model.SetUserSetting(ctx, doer.ID, ListColumnSettingKey(code), strings.Join(clean, ","))
}

func dateText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

func dateTimeText(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02 15:04")
}

func enabledStatusText(status string) string {
	switch status {
	case "enabled":
		return "启用"
	case "disabled":
		return "停用"
	}
	return status
}

// leadRequirementFilter matches leads linked to a work item whose title
// contains the text; empty means a lead without any linked work item.
func leadRequirementFilter(f *ListFilter) builder.Cond {
	linked := builder.Select("lead_id").From("odm_work_item_lead")
	conds := make([]builder.Cond, 0, 2)
	if len(f.Values) > 0 {
		titled := builder.Select("id").From("odm_work_item").Where(builder.Expr("LOWER(title) LIKE ?", "%"+strings.ToLower(f.Values[0])+"%"))
		conds = append(conds, builder.In("id", builder.Select("lead_id").From("odm_work_item_lead").Where(builder.In("work_item_id", titled))))
	}
	if f.Empty {
		conds = append(conds, builder.NotIn("id", linked))
	}
	if len(conds) > 0 {
		return builder.Or(conds...)
	}
	if f.NotEmpty {
		return builder.In("id", linked)
	}
	return nil
}

func init() {
	RegisterListColumns("customer", "customer",
		&ListColumn{Key: "name", Field: "customer_name", Label: "客户名称 / 编码", Fixed: true, ExportAlso: "code", Text: func(r any) string { return r.(*odm_model.Customer).CustomerName }},
		&ListColumn{Key: "code", Field: "customer_code", Label: "客户编码", Text: func(r any) string { return r.(*odm_model.Customer).CustomerCode }},
		&ListColumn{Key: "country", Field: "country", Label: "国家 / 地区", Default: true, IncludeLegacyOptionLabels: true, Text: func(r any) string { return r.(*odm_model.Customer).DictionaryLabels["country"] }},
		&ListColumn{Key: "contact", FilterType: odm_model.ColumnFieldText, Filter: SubqueryTextFilter("id", "odm_customer_contact", "customer_id", "name"), Label: "主联系人", Default: true, Text: func(r any) string {
			if c := r.(*odm_model.Customer).PrimaryContact; c != nil {
				return strings.TrimSpace(c.Name)
			}
			return ""
		}},
		&ListColumn{Key: "phone", FilterType: odm_model.ColumnFieldText, Filter: SubqueryTextFilter("id", "odm_customer_contact", "customer_id", "phone"), Label: "主联系人电话", Text: func(r any) string {
			if c := r.(*odm_model.Customer).PrimaryContact; c != nil {
				return strings.TrimSpace(c.Phone)
			}
			return ""
		}},
		&ListColumn{Key: "email", FilterType: odm_model.ColumnFieldText, Filter: SubqueryTextFilter("id", "odm_customer_contact", "customer_id", "email"), Label: "主联系人邮箱", Text: func(r any) string {
			if c := r.(*odm_model.Customer).PrimaryContact; c != nil {
				return strings.TrimSpace(c.Email)
			}
			return ""
		}},
		&ListColumn{Key: "address", Field: "address", Label: "地址", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Customer).Address) }},
		&ListColumn{Key: "customer_type", Field: "customer_type", Label: "客户类型", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Customer).CustomerType) }},
		&ListColumn{Key: "cooperation_status", Field: "cooperation_status", Label: "合作状态", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Customer).CooperationStatus) }},
		&ListColumn{Key: "market", Field: "market", Label: "所属市场", IncludeLegacyOptionLabels: true, Text: func(r any) string { return r.(*odm_model.Customer).DictionaryLabels["market"] }},
		&ListColumn{Key: "customer_group", Field: "customer_group", Label: "客户群组", Text: func(r any) string { return r.(*odm_model.Customer).DictionaryLabels["customer_group"] }},
		&ListColumn{Key: "customer_grade", Field: "customer_grade", Label: "客户级别", Text: func(r any) string { return r.(*odm_model.Customer).DictionaryLabels["customer_grade"] }},
		&ListColumn{Key: "customer_source", Field: "customer_source", Label: "客户来源", Text: func(r any) string { return r.(*odm_model.Customer).DictionaryLabels["customer_source"] }},
		&ListColumn{Key: "customer_nature", Field: "customer_nature", Label: "客户性质", Text: func(r any) string { return r.(*odm_model.Customer).DictionaryLabels["customer_nature"] }},
		&ListColumn{Key: "industry", Field: "industry", Label: "行业", Text: func(r any) string { return r.(*odm_model.Customer).DictionaryLabels["industry"] }},
		&ListColumn{Key: "website", Field: "website", Label: "公司网址", Text: func(r any) string { return r.(*odm_model.Customer).Website }},
		&ListColumn{Key: "scale", Field: "scale", Label: "规模", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Customer).Scale) }},
		&ListColumn{Key: "status", Field: "status", Label: "状态", Default: true, Text: func(r any) string { return enabledStatusText(r.(*odm_model.Customer).Status) }},
		&ListColumn{Key: "updated", Field: "updated_at", Label: "最近更新", Text: func(r any) string { return dateTimeText(r.(*odm_model.Customer).UpdatedAt) }},
	)

	RegisterListColumns("material", "material",
		&ListColumn{Key: "name", Field: "material_name", Label: "物料名称 / 编码", Fixed: true, ExportAlso: "code", Text: func(r any) string { return r.(*odm_model.Material).MaterialName }},
		&ListColumn{Key: "code", Field: "material_code", Label: "物料编码", Text: func(r any) string { return r.(*odm_model.Material).MaterialCode }},
		&ListColumn{Key: "thumb", Label: "图片", Default: true},
		&ListColumn{Key: "category", Field: "category_id", Label: "分类", Default: true, Text: func(r any) string { return r.(*odm_model.Material).CategoryName }},
		&ListColumn{Key: "spec", Field: "specification", Label: "规格", Default: true, Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Material).Specification) }},
		&ListColumn{Key: "unit", FilterType: odm_model.ColumnFieldEnum, Filter: materialUnitFilter, FilterOptions: materialUnitFilterOptions, Label: "单位", Default: true, Text: func(r any) string {
			material := r.(*odm_model.Material)
			if material.UnitLabel != "" {
				return material.UnitLabel
			}
			return strings.TrimSpace(material.Unit)
		}},
		&ListColumn{Key: "inquiry", Field: "inquiry_status", Label: "询价状态", Default: true, Text: func(r any) string { return r.(*odm_model.Material).InquiryStatusLabel() }},
		&ListColumn{Key: "brand", Field: "brand", Label: "品牌", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Material).Brand) }},
		&ListColumn{Key: "model", Field: "model", Label: "型号", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Material).Model) }},
		&ListColumn{Key: "manufacturer", Field: "manufacturer", Label: "制造商", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Material).Manufacturer) }},
		&ListColumn{Key: "purchase_price", Field: "purchase_price", Label: "采购价", Perm: "odm:material:purchase-price", Text: func(r any) string {
			m := r.(*odm_model.Material)
			return strconv.FormatFloat(m.PurchasePrice, 'f', -1, 64) + " " + m.Currency
		}},
		&ListColumn{Key: "status", Field: "status", Label: "状态", Default: true, Text: func(r any) string { return enabledStatusText(r.(*odm_model.Material).Status) }},
		&ListColumn{Key: "updated", Field: "updated_at", Label: "最近更新", Text: func(r any) string { return dateTimeText(r.(*odm_model.Material).UpdatedAt) }},
	)

	RegisterListColumns("lead", "lead",
		&ListColumn{Key: "name", Field: "name", Label: "线索名称 / 编号", Fixed: true, ExportAlso: "code", Text: func(r any) string { return r.(*LeadView).Name }},
		&ListColumn{Key: "code", Field: "lead_code", Label: "线索编号", Text: func(r any) string { return r.(*LeadView).LeadCode }},
		&ListColumn{Key: "customer", FilterType: odm_model.ColumnFieldText, Filter: RelatedTextFilter("customer_id", "odm_customer", "customer_name"), Label: "客户", Default: true, Text: func(r any) string { return r.(*LeadView).CustomerName }},
		&ListColumn{Key: "requirement", FilterType: odm_model.ColumnFieldText, Filter: leadRequirementFilter, Label: "关联工作事项", Default: true, Text: func(r any) string {
			v := r.(*LeadView)
			if len(v.Requirements) == 0 {
				return ""
			}
			return v.Requirements[0].Title
		}},
		&ListColumn{Key: "project", FilterType: odm_model.ColumnFieldText, Filter: RelatedTextFilter("project_id", "odm_project", "project_name"), Label: "机会点", Default: true, Text: func(r any) string { return r.(*LeadView).ProjectName }},
		&ListColumn{Key: "category", Field: "product_category", Label: "产品品类", Default: true, Text: func(r any) string { return r.(*LeadView).ProductCategory }},
		&ListColumn{Key: "product", FilterType: odm_model.ColumnFieldText, Filter: RelatedTextFilter("product_id", "odm_product", "product_name"), Label: "产品仓库", Default: true, Text: func(r any) string { return r.(*LeadView).ProductName }},
		&ListColumn{Key: "amount", Field: "expected_amount_fen", Scale: 100, Label: "预计金额", Default: true, Text: func(r any) string { return r.(*LeadView).ExpectedAmountText }},
		&ListColumn{Key: "rate", Field: "conversion_rate", Label: "转化概率", Default: true, Text: func(r any) string { return strconv.Itoa(r.(*LeadView).ConversionRate) + "%" }},
		&ListColumn{Key: "weighted", Label: "加权目标", Default: true, Text: func(r any) string { return r.(*LeadView).WeightedAmountText }},
		&ListColumn{Key: "status", Field: "status", Label: "状态", Default: true, Text: func(r any) string { return r.(*LeadView).StatusLabel }},
		&ListColumn{Key: "owner", Field: "owner_id", Label: "负责人", Text: func(r any) string { return r.(*LeadView).OwnerName }},
		&ListColumn{Key: "close_at", Field: "expected_close_at", Label: "预计成交日期", Text: func(r any) string { return r.(*LeadView).ExpectedCloseAtText }},
		&ListColumn{Key: "updated", Field: "updated_at", Label: "最近更新", Default: true, Text: func(r any) string { return dateTimeText(r.(*LeadView).UpdatedAt) }},
	)

	RegisterListColumns("order", "project_order",
		&ListColumn{Key: "name", Field: "order_code", Label: "订单编号 / 名称", Fixed: true, ExportAlso: "order_name", Text: func(r any) string { return r.(*OrderListItem).OrderCode }},
		&ListColumn{Key: "order_name", Field: "order_name", Label: "订单名称", Text: func(r any) string { return r.(*OrderListItem).OrderName }},
		&ListColumn{Key: "customer", Field: "customer_name", Label: "客户", Default: true, Text: func(r any) string { return r.(*OrderListItem).CustomerName }},
		&ListColumn{Key: "customer_po", Field: "customer_po", Label: "客户 PO", Default: true, Text: func(r any) string { return r.(*OrderListItem).CustomerPO }},
		&ListColumn{Key: "project", FilterType: odm_model.ColumnFieldText, Filter: RelatedTextFilter("project_id", "odm_project", "project_name"), Label: "机会点", Default: true, Text: func(r any) string { return r.(*OrderListItem).ProjectName }},
		&ListColumn{Key: "currency", Field: "currency", Label: "币种", Default: true, Text: func(r any) string { return r.(*OrderListItem).Currency }},
		&ListColumn{Key: "quantity", Field: "quantity", Label: "数量", Default: true, Text: func(r any) string { return strconv.FormatInt(r.(*OrderListItem).Quantity, 10) }},
		&ListColumn{Key: "amount", Field: "amount_fen", Scale: 100, Label: "金额", Default: true, Text: func(r any) string { return r.(*OrderListItem).AmountText }},
		&ListColumn{Key: "status", Field: "order_status", Label: "状态", Default: true, Text: func(r any) string { return r.(*OrderListItem).StatusLabel }},
		&ListColumn{Key: "progress", Label: "交付 / 回款", Default: true, Text: func(r any) string {
			v := r.(*OrderListItem)
			return v.DeliveryStatusLabel + " / " + v.PaymentStatusLabel
		}},
		&ListColumn{Key: "ordered_at", Field: "ordered_at", Label: "下单日期", Default: true, Text: func(r any) string { return dateText(r.(*OrderListItem).OrderedAt) }},
		&ListColumn{Key: "payment_terms", Field: "payment_terms", Label: "付款条件", Text: func(r any) string { return r.(*OrderListItem).PaymentTerms }},
		&ListColumn{Key: "shipping_method", Field: "shipping_method", Label: "运输方式", Text: func(r any) string { return r.(*OrderListItem).ShippingMethod }},
		&ListColumn{Key: "remark", Field: "remark", Label: "备注", Text: func(r any) string { return r.(*OrderListItem).Remark }},
	)

	RegisterListColumns("task", "project_task",
		&ListColumn{Key: "name", Field: "task_title", Label: "任务名称 / 编号", Fixed: true, ExportAlso: "code", Text: func(r any) string { return r.(*ProjectTaskItem).TaskTitle }},
		&ListColumn{Key: "code", Field: "task_code", Label: "任务编号", Text: func(r any) string { return r.(*ProjectTaskItem).TaskCode }},
		&ListColumn{Key: "type", Field: "task_type", Label: "类型", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).TypeLabel }},
		&ListColumn{Key: "lead", FilterType: odm_model.ColumnFieldText, Filter: RelatedTextFilter("lead_id", "odm_lead", "name"), Label: "关联线索", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).LeadName }},
		&ListColumn{Key: "project", FilterType: odm_model.ColumnFieldText, Filter: RelatedTextFilter("project_id", "odm_project", "project_name"), Label: "所属机会点", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).ProjectName }},
		&ListColumn{Key: "product", FilterType: odm_model.ColumnFieldText, Filter: RelatedTextFilter("product_id", "odm_product", "product_name"), Label: "关联产品", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).ProductName }},
		&ListColumn{Key: "status", Field: "task_status", Label: "状态", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).StatusLabel }},
		&ListColumn{Key: "assignee", Field: "assignee_id", Label: "处理人", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).AssigneeName }},
		&ListColumn{Key: "initiator", Field: "initiator_id", Label: "发起人", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).InitiatorName }},
		&ListColumn{Key: "created", Field: "created_at", Label: "创建时间", Default: true, Text: func(r any) string { return dateTimeText(r.(*ProjectTaskItem).CreatedAt) }},
		&ListColumn{Key: "due", Field: "due_at", Label: "截止日期", Default: true, Text: func(r any) string { return dateText(r.(*ProjectTaskItem).DueAt) }},
	)
}

// ListDateTimeText formats a list time cell for router-side column texts.
func ListDateTimeText(t time.Time) string { return dateTimeText(t) }

// ListEnabledText is the 启用/停用 text of a status cell.
func ListEnabledText(status string) string { return enabledStatusText(status) }
