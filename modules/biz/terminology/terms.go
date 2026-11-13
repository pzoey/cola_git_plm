// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package terminology

import "strings"

var terms = map[string][2]string{
	"composition":                {"产品组成", "Product composition"},
	"snapshot_name":              {"该版名称", "Version name"},
	"quantity":                   {"数量", "Quantity"},
	"remove_row":                 {"删除项", "Remove item"},
	"add_row":                    {"添加物料", "Add material"},
	"preview_changes":            {"预览变更", "Preview changes"},
	"change_summary":             {"变更摘要", "Change summary"},
	"no_changes":                 {"没有实际变更。", "No actual changes."},
	"empty_composition":          {"当前组成草稿为空。", "This composition draft is empty."},
	"composition_preview_hint":   {"表格与CSV读取同一版本的组成。当前仅预览，不会写入正式版本。", "The table and CSV show the same version. Previewing does not write to a formal version."},
	"invalid_composition":        {"组成文件不存在或格式不符合要求；请检查表头、行标识、物料、正数数量和Schema版本。已输入的内容不会写入Git。", "Composition files are missing or invalid. Check headers, row IDs, materials, positive quantities and schema versions. Entered content is not written to Git."},
	"inactive_snapshot_warning":  {"原样保留的历史物料已停用", "An unchanged historical material is inactive"},
	"products":                   {"产品", "Products"},
	"new_product":                {"新增产品", "New product"},
	"new_product_hint":           {"创建私有产品资料库及标准组成草稿，初始负责人为创建人；之后可编辑产品信息。", "Create a private product repository with a standard composition draft. You are its initial owner; product details can be edited later."},
	"initialization_pending":     {"产品创建尚未完成，已完成步骤会保留。请从产品列表继续创建。", "Creation is incomplete. Completed steps are retained. Resume from the product catalog."},
	"initialization_changed":     {"初始化内容已改变，请检查已有文件和保护规则，不会覆盖或删除已有内容。", "Initialization has changed. Review the existing files and protection; nothing is overwritten or deleted."},
	"pending_products":           {"待完成的产品创建", "Incomplete product creation"},
	"initialization_step_failed": {"上次创建未完成，可继续重试；若重复失败，请联系管理员查看创建日志。", "The previous attempt did not finish. Retry, or ask the administrator to inspect the creation log if it keeps failing."},
	"retry_initialization":       {"继续创建", "Resume creation"},
	"register_product":           {"登记已有产品", "Register existing product"},
	"edit_product":               {"编辑产品", "Edit product"},
	"product_code":               {"产品编码", "Product code"},
	"product_name":               {"当前产品名", "Current product name"},
	"product_owner":              {"产品负责人", "Product owner"},
	"product_repository":         {"产品资料库", "Product asset repository"},
	"product_hint":               {"仅登记为产品的资料库出现在这里。产品当前名称与版本快照分别维护。", "Only registered product repositories appear here. Current names and version snapshots are maintained separately."},
	"register_hint":              {"选择已有资料库登记为产品，不修改其文件或历史。", "Register an existing asset repository without changing its files or history."},
	"duplicate_product":          {"产品编码或资料库已登记，请检查后重试。", "The product code or repository is already registered."},
	"empty_products":             {"没有符合条件的产品。", "No matching products."},
	"no_product_repos":           {"暂无可登记的产品资料库。", "No repositories are available to register."},
	"cards":                      {"卡片", "Cards"},
	"table":                      {"表格", "Table"},
	"formal_release":             {"当前正式版本", "Current formal release"},
	"no_formal_release":          {"暂无正式版本", "No formal release"},
	"engineering_assets":         {"工程资料", "Engineering assets"},
	"change_history":             {"变更记录", "Change history"},
	"work_schemes":               {"研发方案", "Work branches"},
	"sops":                       {"项目 SOP", "Project SOPs"},
	"issue_types":                {"事项类别", "Work item types"},
	"edit_issue_type":            {"编辑事项类别", "Edit work item type"},
	"template_path":              {"工单模板路径（可选）", "Issue template path (optional)"},
	"default_description":        {"默认说明", "Default description"},
	"sop_hint":                   {"两套标准事项清单用于启动新项目；修改类别只影响以后的项目。", "These two standard checklists start new projects. Type changes affect future projects only."},
	"required":                   {"必要事项", "Required item"},
	"baseline_required":          {"需要选择既有产品及指定正式版本。", "An existing product and a specific formal release are required."},
	"type_disabled":              {"必要事项类别已停用，请由企业负责人调整后再启动项目。", "A required type is inactive. Ask the enterprise owner to enable it before starting a project."},
	"disable_type":               {"停用此事项类别", "Deactivate this work item type"},
	"workbench":                  {"工程工作台", "Engineering workspace"},
	"spaces":                     {"企业空间", "Enterprise spaces"},
	"choose_space":               {"选择企业空间，进入工程资料与协作。", "Choose an enterprise space for engineering assets and collaboration."},
	"no_spaces":                  {"你尚未加入企业空间，请联系企业负责人。", "You have not joined an enterprise space. Contact its owner."},
	"assets":                     {"资料空间", "Asset spaces"},
	"issues":                     {"工作事项", "Work items"},
	"pulls":                      {"变更申请", "Change requests"},
	"projects":                   {"项目看板", "Project boards"},
	"materials":                  {"基础物料", "Materials"},
	"new_material":               {"新增物料", "New material"},
	"edit_material":              {"编辑物料", "Edit material"},
	"code":                       {"物料编码", "Material code"},
	"code_hint":                  {"编码保存后不可更改或复用；使用字母、数字、点、横线或下划线。", "Codes are immutable and cannot be reused. Use letters, digits, dots, hyphens or underscores."},
	"name":                       {"名称", "Name"},
	"category":                   {"类别", "Category"},
	"spec":                       {"规格型号", "Specification"},
	"unit":                       {"计量单位", "Unit"},
	"notes":                      {"备注", "Notes"},
	"disabled":                   {"已停用", "Inactive"},
	"disable":                    {"停用此物料", "Deactivate this material"},
	"active":                     {"有效", "Active"},
	"search":                     {"查询", "Search"},
	"active_only":                {"仅有效物料", "Active materials only"},
	"empty_materials":            {"没有符合条件的物料。", "No matching materials."},
	"save":                       {"保存", "Save"},
	"cancel":                     {"取消", "Cancel"},
	"edit":                       {"编辑", "Edit"},
	"invalid":                    {"请检查必填字段、长度及格式。", "Check required fields, lengths and formats."},
	"duplicate":                  {"该企业已有相同编码，停用编码也不能复用。", "This enterprise already has this code. Inactive codes cannot be reused."},
	"conflict":                   {"记录已被其他人修改，请重新加载后再保存。", "This record changed. Reload before saving."},
	"previous":                   {"上一页", "Previous"},
	"next":                       {"下一页", "Next"},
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
