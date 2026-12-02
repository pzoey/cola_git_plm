// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	odm_service "gitea.dev/services/odm"

	"xorm.io/builder"
)

// Column definitions of the standalone lists whose table header is fixed in
// the template (no personal column settings). They drive the column header
// filters and sort (Field / Filter, see odm_service.ListColumn) and the Excel
// export; every column is a default column, so the export writes the same
// columns the page shows.

// brandListRow is one exported brand with its customer name.
type brandListRow struct {
	*odm_model.Brand
	CustomerName string
}

// requirementLeadFilter matches work items by the code or name of a linked
// lead; empty means no lead is linked yet.
func requirementLeadFilter(f *odm_service.ListFilter) builder.Cond {
	linked := builder.Select("work_item_id").From("odm_work_item_lead")
	conds := make([]builder.Cond, 0, 2)
	if len(f.Values) > 0 {
		like := "%" + strings.ToLower(f.Values[0]) + "%"
		leads := builder.Select("id").From("odm_lead").Where(builder.Or(
			builder.Expr("LOWER(lead_code) LIKE ?", like), builder.Expr("LOWER(name) LIKE ?", like)))
		conds = append(conds, builder.In("id", builder.Select("work_item_id").From("odm_work_item_lead").Where(builder.In("lead_id", leads))))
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

func requirementStatusText(status string) string {
	switch status {
	case odm_model.RequirementStatusClosed:
		return "已关闭"
	case odm_model.RequirementStatusActive:
		return "处理中"
	}
	return "待跟进"
}

var attributeDataTypeLabels = map[string]string{
	"text": "单行文本", "textarea": "多行文本", "number": "数字", "date": "日期", "datetime": "日期时间",
	"boolean": "是/否", "select": "单选", "multi_select": "多选", "url": "链接",
}

func categoryTypeText(categoryType string) string {
	if categoryType == odm_model.CategoryTypeMaterial {
		return "物料"
	}
	return "产品"
}

func yuanText(prefix, text string) string {
	if text == "" {
		return ""
	}
	return prefix + text
}

func init() {
	type col = odm_service.ListColumn
	text := odm_model.ColumnFieldText

	odm_service.RegisterListColumns("project", "project",
		&col{Key: "name", Field: "project_name", Label: "机会点", Fixed: true, ExportAlso: "code", Text: func(r any) string { return r.(*odm_service.ProjectSummary).ProjectName }},
		&col{Key: "code", Field: "project_code", Label: "机会点编号", Text: func(r any) string { return r.(*odm_service.ProjectSummary).ProjectCode }},
		&col{Key: "customer", Field: "customer_name", Label: "客户", Default: true, Text: func(r any) string { return r.(*odm_service.ProjectSummary).CustomerName }},
		&col{Key: "owner", Field: "owner_id", Label: "机会点负责人", Default: true, Text: func(r any) string { return r.(*odm_service.ProjectSummary).OwnerName }},
		&col{Key: "stage", Field: "project_stage", Label: "业务阶段", Default: true, Text: func(r any) string { return r.(*odm_service.ProjectSummary).StageLabel }},
		&col{Key: "status", Field: "project_status", Label: "执行状态", Default: true, Text: func(r any) string { return r.(*odm_service.ProjectSummary).StatusLabel }},
		&col{Key: "state", Field: "project_state", Label: "管理状态", Default: true, Text: func(r any) string { return r.(*odm_service.ProjectSummary).StateLabel }},
		&col{Key: "brand", FilterType: text, Filter: odm_service.RelatedTextFilter("brand_id", "odm_brand", "brand_name"), Label: "品牌", Default: true, Text: func(r any) string { return r.(*odm_service.ProjectSummary).BrandName }},
		&col{Key: "lead_amount", Label: "线索预计金额", Default: true, Text: func(r any) string {
			if p := r.(*odm_service.ProjectSummary); p.HasLeadAmount {
				return yuanText("￥", p.LeadAmountText)
			}
			return ""
		}},
		&col{Key: "weighted", Label: "加权销售目标", Default: true, Text: func(r any) string {
			if p := r.(*odm_service.ProjectSummary); p.HasLeadAmount {
				return yuanText("￥", p.WeightedAmountText)
			}
			return ""
		}},
		&col{Key: "order_count", Label: "订单数量", Default: true, Text: func(r any) string { return strconv.FormatInt(r.(*odm_service.ProjectSummary).OrderCount, 10) }},
		&col{Key: "order_amount", Label: "订单金额", Default: true, Text: func(r any) string { return yuanText("￥", r.(*odm_service.ProjectSummary).OrderAmountText) }},
	)

	odm_service.RegisterListColumns("requirement", "requirement",
		&col{Key: "name", Field: "title", Label: "工作事项标题 / 编号", Fixed: true, ExportAlso: "code", Text: func(r any) string { return r.(*requirementListRow).Title }},
		&col{Key: "code", Field: "requirement_code", Label: "工作事项编号", Text: func(r any) string { return r.(*requirementListRow).RequirementCode }},
		&col{Key: "customer", FilterType: text, Filter: odm_service.RelatedTextFilter("customer_id", "odm_customer", "customer_name"), Label: "客户", Default: true, Text: func(r any) string { return r.(*requirementListRow).CustomerName }},
		&col{Key: "type", FilterType: text, Filter: odm_service.ColumnFilter("requirement_type"), Label: "工作事项分类", Default: true, Text: func(r any) string { return r.(*requirementListRow).RequirementType }},
		&col{Key: "priority", Field: "priority", Label: "优先级", Default: true, Text: func(r any) string { return r.(*requirementListRow).PriorityLabel() }},
		&col{Key: "lead", FilterType: text, Filter: requirementLeadFilter, Label: "所属线索", Default: true, Text: func(r any) string {
			row := r.(*requirementListRow)
			if row.LeadCode != "" {
				return row.LeadCode
			}
			return row.LeadName
		}},
		&col{Key: "status", Field: "status", Label: "工作事项状态", Default: true, Text: func(r any) string { return requirementStatusText(r.(*requirementListRow).Status) }},
		&col{Key: "updated", Field: "updated_at", Label: "最近更新", Default: true, Text: func(r any) string { return odm_service.ListDateTimeText(r.(*requirementListRow).UpdatedAt) }},
	)

	odm_service.RegisterListColumns("brand", "brand",
		&col{Key: "name", Field: "brand_name", Label: "品牌名称", Fixed: true, Text: func(r any) string { return r.(*brandListRow).BrandName }},
		&col{Key: "customer", FilterType: text, Filter: odm_service.RelatedTextFilter("customer_id", "odm_customer", "customer_name"), Label: "所属客户", Default: true, Text: func(r any) string { return r.(*brandListRow).CustomerName }},
		&col{Key: "description", Field: "description", Label: "品牌说明", Default: true, Text: func(r any) string { return r.(*brandListRow).Description }},
		&col{Key: "status", Field: "status", Label: "状态", Default: true, Text: func(r any) string { return odm_service.ListEnabledText(r.(*brandListRow).Status) }},
		&col{Key: "updated", Field: "updated_at", Label: "更新时间", Default: true, Text: func(r any) string { return odm_service.ListDateTimeText(r.(*brandListRow).UpdatedAt) }},
	)

	odm_service.RegisterListColumns("supplier", "supplier",
		&col{Key: "code", Field: "supplier_code", Label: "供应商编码", Fixed: true, Text: func(r any) string { return r.(*odm_model.Supplier).SupplierCode }},
		&col{Key: "name", Field: "supplier_name", Label: "供应商名称", Default: true, Text: func(r any) string { return r.(*odm_model.Supplier).SupplierName }},
		&col{Key: "remark", Field: "remark", Label: "备注", Default: true, Text: func(r any) string { return r.(*odm_model.Supplier).Remark }},
		&col{Key: "status", Field: "status", Label: "状态", Default: true, Text: func(r any) string { return odm_service.ListEnabledText(r.(*odm_model.Supplier).Status) }},
	)

	odm_service.RegisterListColumns("category", "category",
		&col{Key: "name", Field: "name", Label: "分类名称", Fixed: true, Text: func(r any) string { return r.(*odm_model.Category).Name }},
		&col{Key: "code", Field: "code", Label: "分类编码", Default: true, Text: func(r any) string { return r.(*odm_model.Category).Code }},
		&col{Key: "type", Field: "category_type", Label: "历史类型", Default: true, Text: func(r any) string { return categoryTypeText(r.(*odm_model.Category).CategoryType) }},
		&col{Key: "owner", FilterType: odm_model.ColumnFieldUser, Filter: odm_service.ColumnFilter("material_owner_id"), Label: "物料负责人", Default: true, Text: func(r any) string {
			if c := r.(*odm_model.Category); c.MaterialOwnerConfigured {
				return c.MaterialOwnerName
			}
			return "待配置"
		}},
		&col{Key: "description", Field: "description", Label: "分类说明", Default: true, Text: func(r any) string { return r.(*odm_model.Category).Description }},
		&col{Key: "attributes", Label: "属性数量", Default: true, Text: func(r any) string { return strconv.FormatInt(r.(*odm_model.Category).AttributeCount, 10) }},
		&col{Key: "linked", Label: "关联数量", Default: true, Text: func(r any) string {
			c := r.(*odm_model.Category)
			if c.CategoryType == odm_model.CategoryTypeMaterial {
				return strconv.FormatInt(c.MaterialCount, 10)
			}
			return strconv.FormatInt(c.ProductCount, 10)
		}},
		&col{Key: "status", Field: "status", Label: "状态", Default: true, Text: func(r any) string { return odm_service.ListEnabledText(r.(*odm_model.Category).Status) }},
	)

	odm_service.RegisterListColumns("attribute", "attribute",
		&col{Key: "id", Label: "ID", Fixed: true, Text: func(r any) string { return strconv.FormatInt(r.(*odm_model.Attribute).ID, 10) }},
		&col{Key: "name", Field: "attribute_name", Label: "属性名称", Default: true, Text: func(r any) string { return r.(*odm_model.Attribute).AttributeName }},
		&col{Key: "code", Field: "attribute_code", Label: "属性编码", Default: true, Text: func(r any) string { return r.(*odm_model.Attribute).AttributeCode }},
		&col{Key: "data_type", Field: "data_type", Label: "数据类型", Default: true, Text: func(r any) string {
			dataType := r.(*odm_model.Attribute).DataType
			if label := attributeDataTypeLabels[dataType]; label != "" {
				return label
			}
			return dataType
		}},
		&col{Key: "unit", Field: "unit", Label: "单位", Default: true, Text: func(r any) string { return r.(*odm_model.Attribute).Unit }},
		&col{Key: "description", Field: "description", Label: "说明", Default: true, Text: func(r any) string { return r.(*odm_model.Attribute).Description }},
		&col{Key: "status", Field: "status", Label: "状态", Default: true, Text: func(r any) string { return odm_service.ListEnabledText(r.(*odm_model.Attribute).Status) }},
	)

	odm_service.RegisterListColumns("product", "product",
		&col{Key: "name", Field: "product_name", Label: "产品名称 / 编码", Fixed: true, ExportAlso: "code", Text: func(r any) string { return r.(*odm_model.Product).ProductName }},
		&col{Key: "code", Field: "product_code", Label: "产品编码", Text: func(r any) string { return r.(*odm_model.Product).ProductCode }},
		&col{Key: "description", Field: "description", Label: "产品描述", Default: true, Text: func(r any) string { return r.(*odm_model.Product).Description }},
		&col{Key: "updated", Field: "updated_at", Label: "最近更新", Default: true, Text: func(r any) string { return odm_service.ListDateTimeText(r.(*odm_model.Product).UpdatedAt) }},
	)
}
