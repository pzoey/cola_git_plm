// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"strconv"
	"strings"
	"time"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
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

var listColumnRegistry = map[string][]*ListColumn{}

func registerListColumns(code string, cols ...*ListColumn) {
	listColumnRegistry[code] = cols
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
func ResolveListColumns(ctx context.Context, doer *user_model.User, code string, hasPerm func(string) bool) *ListColumns {
	defs := listColumnRegistry[code]
	allowed := make([]*ListColumn, 0, len(defs))
	for _, col := range defs {
		if col.Perm != "" && (hasPerm == nil || !hasPerm(col.Perm)) {
			continue
		}
		allowed = append(allowed, col)
	}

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
func SaveListColumnPreference(ctx context.Context, doer *user_model.User, code string, keys []string) error {
	known := map[string]bool{}
	for _, col := range listColumnRegistry[code] {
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

func init() {
	registerListColumns("customer",
		&ListColumn{Key: "name", Label: "客户名称 / 编码", Fixed: true, ExportAlso: "code", Text: func(r any) string { return r.(*odm_model.Customer).CustomerName }},
		&ListColumn{Key: "code", Label: "客户编码", Text: func(r any) string { return r.(*odm_model.Customer).CustomerCode }},
		&ListColumn{Key: "country", Label: "国家 / 地区", Default: true, Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Customer).Country) }},
		&ListColumn{Key: "contact", Label: "主联系人", Default: true, Text: func(r any) string {
			if c := r.(*odm_model.Customer).PrimaryContact; c != nil {
				return strings.TrimSpace(c.Name)
			}
			return ""
		}},
		&ListColumn{Key: "phone", Label: "主联系人电话", Text: func(r any) string {
			if c := r.(*odm_model.Customer).PrimaryContact; c != nil {
				return strings.TrimSpace(c.Phone)
			}
			return ""
		}},
		&ListColumn{Key: "email", Label: "主联系人邮箱", Text: func(r any) string {
			if c := r.(*odm_model.Customer).PrimaryContact; c != nil {
				return strings.TrimSpace(c.Email)
			}
			return ""
		}},
		&ListColumn{Key: "address", Label: "地址", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Customer).Address) }},
		&ListColumn{Key: "customer_type", Label: "客户类型", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Customer).CustomerType) }},
		&ListColumn{Key: "cooperation_status", Label: "合作状态", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Customer).CooperationStatus) }},
		&ListColumn{Key: "market", Label: "市场", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Customer).Market) }},
		&ListColumn{Key: "scale", Label: "规模", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Customer).Scale) }},
		&ListColumn{Key: "updated", Label: "最近更新", Text: func(r any) string { return dateTimeText(r.(*odm_model.Customer).UpdatedAt) }},
	)

	registerListColumns("material",
		&ListColumn{Key: "name", Label: "物料名称 / 编码", Fixed: true, ExportAlso: "code", Text: func(r any) string { return r.(*odm_model.Material).MaterialName }},
		&ListColumn{Key: "code", Label: "物料编码", Text: func(r any) string { return r.(*odm_model.Material).MaterialCode }},
		&ListColumn{Key: "thumb", Label: "图片", Default: true},
		&ListColumn{Key: "category", Label: "分类", Default: true, Text: func(r any) string { return r.(*odm_model.Material).CategoryName }},
		&ListColumn{Key: "spec", Label: "规格", Default: true, Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Material).Specification) }},
		&ListColumn{Key: "unit", Label: "单位", Default: true, Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Material).Unit) }},
		&ListColumn{Key: "inquiry", Label: "询价状态", Default: true, Text: func(r any) string { return r.(*odm_model.Material).InquiryStatusLabel() }},
		&ListColumn{Key: "brand", Label: "品牌", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Material).Brand) }},
		&ListColumn{Key: "model", Label: "型号", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Material).Model) }},
		&ListColumn{Key: "manufacturer", Label: "制造商", Text: func(r any) string { return strings.TrimSpace(r.(*odm_model.Material).Manufacturer) }},
		&ListColumn{Key: "purchase_price", Label: "采购价", Perm: "odm:material:purchase-price", Text: func(r any) string {
			m := r.(*odm_model.Material)
			return strconv.FormatFloat(m.PurchasePrice, 'f', -1, 64) + " " + m.Currency
		}},
		&ListColumn{Key: "updated", Label: "最近更新", Text: func(r any) string { return dateTimeText(r.(*odm_model.Material).UpdatedAt) }},
	)

	registerListColumns("lead",
		&ListColumn{Key: "name", Label: "线索名称 / 编号", Fixed: true, ExportAlso: "code", Text: func(r any) string { return r.(*LeadView).Name }},
		&ListColumn{Key: "code", Label: "线索编号", Text: func(r any) string { return r.(*LeadView).LeadCode }},
		&ListColumn{Key: "customer", Label: "客户", Default: true, Text: func(r any) string { return r.(*LeadView).CustomerName }},
		&ListColumn{Key: "requirement", Label: "关联工作事项", Default: true, Text: func(r any) string {
			v := r.(*LeadView)
			if len(v.Requirements) == 0 {
				return ""
			}
			return v.Requirements[0].Title
		}},
		&ListColumn{Key: "project", Label: "机会点", Default: true, Text: func(r any) string { return r.(*LeadView).ProjectName }},
		&ListColumn{Key: "category", Label: "产品品类", Default: true, Text: func(r any) string { return r.(*LeadView).ProductCategory }},
		&ListColumn{Key: "product", Label: "产品仓库", Default: true, Text: func(r any) string { return r.(*LeadView).ProductName }},
		&ListColumn{Key: "amount", Label: "预计金额", Default: true, Text: func(r any) string { return r.(*LeadView).ExpectedAmountText }},
		&ListColumn{Key: "rate", Label: "转化概率", Default: true, Text: func(r any) string { return strconv.Itoa(r.(*LeadView).ConversionRate) + "%" }},
		&ListColumn{Key: "weighted", Label: "加权目标", Default: true, Text: func(r any) string { return r.(*LeadView).WeightedAmountText }},
		&ListColumn{Key: "status", Label: "状态", Default: true, Text: func(r any) string { return r.(*LeadView).StatusLabel }},
		&ListColumn{Key: "owner", Label: "负责人", Text: func(r any) string { return r.(*LeadView).OwnerName }},
		&ListColumn{Key: "close_at", Label: "预计成交日期", Text: func(r any) string { return r.(*LeadView).ExpectedCloseAtText }},
		&ListColumn{Key: "updated", Label: "最近更新", Default: true, Text: func(r any) string { return dateTimeText(r.(*LeadView).UpdatedAt) }},
	)

	registerListColumns("order",
		&ListColumn{Key: "name", Label: "订单编号 / 名称", Fixed: true, ExportAlso: "order_name", Text: func(r any) string { return r.(*OrderListItem).OrderCode }},
		&ListColumn{Key: "order_name", Label: "订单名称", Text: func(r any) string { return r.(*OrderListItem).OrderName }},
		&ListColumn{Key: "customer", Label: "客户", Default: true, Text: func(r any) string { return r.(*OrderListItem).CustomerName }},
		&ListColumn{Key: "customer_po", Label: "客户 PO", Default: true, Text: func(r any) string { return r.(*OrderListItem).CustomerPO }},
		&ListColumn{Key: "project", Label: "机会点", Default: true, Text: func(r any) string { return r.(*OrderListItem).ProjectName }},
		&ListColumn{Key: "currency", Label: "币种", Default: true, Text: func(r any) string { return r.(*OrderListItem).Currency }},
		&ListColumn{Key: "quantity", Label: "数量", Default: true, Text: func(r any) string { return strconv.FormatInt(r.(*OrderListItem).Quantity, 10) }},
		&ListColumn{Key: "amount", Label: "金额", Default: true, Text: func(r any) string { return r.(*OrderListItem).AmountText }},
		&ListColumn{Key: "status", Label: "状态", Default: true, Text: func(r any) string { return r.(*OrderListItem).StatusLabel }},
		&ListColumn{Key: "progress", Label: "交付 / 回款", Default: true, Text: func(r any) string {
			v := r.(*OrderListItem)
			return v.DeliveryStatusLabel + " / " + v.PaymentStatusLabel
		}},
		&ListColumn{Key: "ordered_at", Label: "下单日期", Default: true, Text: func(r any) string { return dateText(r.(*OrderListItem).OrderedAt) }},
		&ListColumn{Key: "payment_terms", Label: "付款条件", Text: func(r any) string { return r.(*OrderListItem).PaymentTerms }},
		&ListColumn{Key: "shipping_method", Label: "运输方式", Text: func(r any) string { return r.(*OrderListItem).ShippingMethod }},
		&ListColumn{Key: "remark", Label: "备注", Text: func(r any) string { return r.(*OrderListItem).Remark }},
	)

	registerListColumns("task",
		&ListColumn{Key: "name", Label: "任务名称 / 编号", Fixed: true, ExportAlso: "code", Text: func(r any) string { return r.(*ProjectTaskItem).TaskTitle }},
		&ListColumn{Key: "code", Label: "任务编号", Text: func(r any) string { return r.(*ProjectTaskItem).TaskCode }},
		&ListColumn{Key: "type", Label: "类型", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).TypeLabel }},
		&ListColumn{Key: "lead", Label: "关联线索", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).LeadName }},
		&ListColumn{Key: "project", Label: "所属机会点", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).ProjectName }},
		&ListColumn{Key: "product", Label: "关联产品", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).ProductName }},
		&ListColumn{Key: "status", Label: "状态", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).StatusLabel }},
		&ListColumn{Key: "assignee", Label: "处理人", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).AssigneeName }},
		&ListColumn{Key: "initiator", Label: "发起人", Default: true, Text: func(r any) string { return r.(*ProjectTaskItem).InitiatorName }},
		&ListColumn{Key: "created", Label: "创建时间", Default: true, Text: func(r any) string { return dateTimeText(r.(*ProjectTaskItem).CreatedAt) }},
		&ListColumn{Key: "due", Label: "截止日期", Default: true, Text: func(r any) string { return dateText(r.(*ProjectTaskItem).DueAt) }},
	)
}
