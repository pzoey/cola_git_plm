// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package terminology

import "strings"

var terms = map[string][2]string{
	"workbench":       {"工程工作台", "Engineering workspace"},
	"spaces":          {"企业空间", "Enterprise spaces"},
	"choose_space":    {"选择企业空间，进入工程资料与协作。", "Choose an enterprise space for engineering assets and collaboration."},
	"no_spaces":       {"你尚未加入企业空间，请联系企业负责人。", "You have not joined an enterprise space. Contact its owner."},
	"assets":          {"资料空间", "Asset spaces"},
	"issues":          {"工作事项", "Work items"},
	"pulls":           {"变更申请", "Change requests"},
	"projects":        {"项目看板", "Project boards"},
	"materials":       {"基础物料", "Materials"},
	"new_material":    {"新增物料", "New material"},
	"edit_material":   {"编辑物料", "Edit material"},
	"code":            {"物料编码", "Material code"},
	"code_hint":       {"编码保存后不可更改或复用；使用字母、数字、点、横线或下划线。", "Codes are immutable and cannot be reused. Use letters, digits, dots, hyphens or underscores."},
	"name":            {"名称", "Name"},
	"category":        {"类别", "Category"},
	"spec":            {"规格型号", "Specification"},
	"unit":            {"计量单位", "Unit"},
	"notes":           {"备注", "Notes"},
	"disabled":        {"已停用", "Inactive"},
	"disable":         {"停用此物料", "Deactivate this material"},
	"active":          {"有效", "Active"},
	"search":          {"查询", "Search"},
	"active_only":     {"仅有效物料", "Active materials only"},
	"empty_materials": {"没有符合条件的物料。", "No matching materials."},
	"save":            {"保存", "Save"},
	"cancel":          {"取消", "Cancel"},
	"edit":            {"编辑", "Edit"},
	"invalid":         {"请检查必填字段、长度及格式。", "Check required fields, lengths and formats."},
	"duplicate":       {"该企业已有相同编码，停用编码也不能复用。", "This enterprise already has this code. Inactive codes cannot be reused."},
	"conflict":        {"记录已被其他人修改，请重新加载后再保存。", "This record changed. Reload before saving."},
	"previous":        {"上一页", "Previous"},
	"next":            {"下一页", "Next"},
}

func Text(language, key string) string {
	pair, ok := terms[key]
	if !ok {
		return key
	}
	if strings.HasPrefix(strings.ToLower(language), "zh") {
		return pair[0]
	}
	return pair[1]
}
