// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	odm_model "gitea.dev/models/odm"
)

// MenuResourceDefinition is one entry of the source registry. Every menu is
// declared here with the real page that renders it, so the database can never
// hold a menu an administrator invented without a frontend page.
//
// ComponentKey names the template that renders the page (the project is server
// rendered; there is no SPA route table), and Path is the HTTP route the menu
// link opens.
type MenuResourceDefinition struct {
	Code         string
	Name         string
	ParentCode   string
	Path         string
	Icon         string
	ComponentKey string
	Description  string
	SortOrder    int
	// MenuType is group, page or button. Left empty, a group component key
	// makes a group and anything else a page.
	MenuType string
	// Perms is the permission identifier of a button (odm:<page>:<action>).
	// A button's code equals its perms; groups and pages leave it empty.
	Perms string
	// Presentation only applies to a group: MenuNavPrimary lists its children
	// directly in the top bar, MenuNavDropdown collapses them into one menu. It
	// shapes the shipped navigation and is not stored in the database.
	Presentation string
}

var (
	menuResourceDefinitions []MenuResourceDefinition
	menuRegistryErrors      []error
)

// RegisterMenuResource adds one menu to the source registry. Cross-entry checks
// (parent existence, group shape, duplicate path) run in
// ValidateMenuResourceRegistry once every definition has been registered.
func RegisterMenuResource(def MenuResourceDefinition) {
	def.Code = strings.TrimSpace(def.Code)
	def.Name = strings.TrimSpace(def.Name)
	def.ParentCode = strings.TrimSpace(def.ParentCode)
	def.Path = strings.TrimSpace(def.Path)
	def.Icon = strings.TrimSpace(def.Icon)
	def.ComponentKey = strings.TrimSpace(def.ComponentKey)
	def.Description = strings.TrimSpace(def.Description)
	def.MenuType = strings.TrimSpace(def.MenuType)
	def.Perms = strings.TrimSpace(def.Perms)
	if def.MenuType == "" {
		if def.ComponentKey == odm_model.MenuComponentGroup {
			def.MenuType = odm_model.MenuTypeGroup
		} else {
			def.MenuType = odm_model.MenuTypePage
		}
	}

	switch {
	case def.Code == "":
		menuRegistryErrors = append(menuRegistryErrors, errors.New("菜单资源缺少编码"))
		return
	case def.Name == "":
		menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("菜单资源 %s 缺少名称", def.Code))
		return
	case def.ComponentKey == "":
		menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("菜单资源 %s 缺少组件标识", def.Code))
		return
	}
	if def.Path != "" && !strings.HasPrefix(def.Path, "/") {
		menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("菜单资源 %s 的页面路径必须以 / 开头", def.Code))
		return
	}
	switch def.MenuType {
	case odm_model.MenuTypeGroup:
		if def.Path != "" || def.ComponentKey != odm_model.MenuComponentGroup {
			menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("菜单分组 %s 不能有页面路径，组件标识必须是 %s", def.Code, odm_model.MenuComponentGroup))
			return
		}
	case odm_model.MenuTypePage:
		if def.Path == "" {
			menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("菜单页面 %s 缺少页面路径", def.Code))
			return
		}
		if def.ComponentKey == odm_model.MenuComponentGroup || def.ComponentKey == odm_model.MenuComponentButton {
			menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("菜单页面 %s 的组件标识不能是 %s", def.Code, def.ComponentKey))
			return
		}
	case odm_model.MenuTypeButton:
		if def.Path != "" || def.ComponentKey != odm_model.MenuComponentButton {
			menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("按钮 %s 不能有页面路径，组件标识必须是 %s", def.Code, odm_model.MenuComponentButton))
			return
		}
		if def.Perms == "" || def.Perms != def.Code {
			menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("按钮 %s 的权限标识必须与编码相同", def.Code))
			return
		}
	default:
		menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("菜单资源 %s 的类型 %s 无效", def.Code, def.MenuType))
		return
	}
	if def.MenuType != odm_model.MenuTypeButton && def.Perms != "" {
		menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("菜单资源 %s 不是按钮，不能声明权限标识", def.Code))
		return
	}
	for _, existing := range menuResourceDefinitions {
		if existing.Code == def.Code {
			menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("菜单资源 %s 重复注册", def.Code))
			return
		}
	}
	menuResourceDefinitions = append(menuResourceDefinitions, def)
}

func registerMenuGroup(code, name, icon, description string, sortOrder int, presentation string) {
	RegisterMenuResource(MenuResourceDefinition{
		Code:         code,
		Name:         name,
		Icon:         icon,
		ComponentKey: odm_model.MenuComponentGroup,
		Description:  description,
		SortOrder:    sortOrder,
		Presentation: presentation,
	})
}

// registerMenuSubGroup adds a group below another group. Inside a primary root
// group it is rendered as its own dropdown in the top bar.
func registerMenuSubGroup(code, name, parentCode, icon, description string, sortOrder int) {
	RegisterMenuResource(MenuResourceDefinition{
		Code:         code,
		Name:         name,
		ParentCode:   parentCode,
		Icon:         icon,
		ComponentKey: odm_model.MenuComponentGroup,
		Description:  description,
		SortOrder:    sortOrder,
		Presentation: MenuNavDropdown,
	})
}

func registerMenuPage(code, name, parentCode, path, icon, componentKey, description string, sortOrder int) {
	RegisterMenuResource(MenuResourceDefinition{
		Code:         code,
		Name:         name,
		ParentCode:   parentCode,
		Path:         path,
		Icon:         icon,
		ComponentKey: componentKey,
		Description:  description,
		SortOrder:    sortOrder,
	})
}

// ListMenuResourceDefinitions returns the registered menus ordered by sort order.
func ListMenuResourceDefinitions() []MenuResourceDefinition {
	items := make([]MenuResourceDefinition, len(menuResourceDefinitions))
	copy(items, menuResourceDefinitions)
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].SortOrder != items[j].SortOrder {
			return items[i].SortOrder < items[j].SortOrder
		}
		return items[i].Code < items[j].Code
	})
	return items
}

// ValidateMenuResourceRegistry checks the cross-entry rules: a parent must be a
// registered group, a group must carry children, and no two pages may share one
// path. It returns the first registry error together with every collected one.
func ValidateMenuResourceRegistry() error {
	if len(menuRegistryErrors) > 0 {
		return errors.Join(menuRegistryErrors...)
	}

	byCode := make(map[string]MenuResourceDefinition, len(menuResourceDefinitions))
	for _, def := range menuResourceDefinitions {
		byCode[def.Code] = def
	}

	childCount := make(map[string]int, len(menuResourceDefinitions))
	pathOwner := make(map[string]string, len(menuResourceDefinitions))
	problems := make([]error, 0)

	for _, def := range menuResourceDefinitions {
		if def.MenuType == odm_model.MenuTypeButton {
			// A button belongs to exactly one page, and its identifier names
			// that page, so a typo can not attach it to another page.
			parent, ok := byCode[def.ParentCode]
			switch {
			case def.ParentCode == "" || !ok:
				problems = append(problems, fmt.Errorf("按钮 %s 的所属页面 %s 未注册", def.Code, def.ParentCode))
			case parent.MenuType != odm_model.MenuTypePage:
				problems = append(problems, fmt.Errorf("按钮 %s 的上级 %s 不是页面", def.Code, def.ParentCode))
			case !strings.HasPrefix(def.Perms, "odm:"+def.ParentCode+":"):
				problems = append(problems, fmt.Errorf("按钮 %s 的权限标识必须以 odm:%s: 开头", def.Code, def.ParentCode))
			}
			continue
		}
		if def.ParentCode != "" {
			parent, ok := byCode[def.ParentCode]
			if !ok {
				problems = append(problems, fmt.Errorf("菜单资源 %s 的上级 %s 未注册", def.Code, def.ParentCode))
				continue
			}
			if parent.MenuType != odm_model.MenuTypeGroup {
				problems = append(problems, fmt.Errorf("菜单资源 %s 的上级 %s 不是分组", def.Code, def.ParentCode))
			}
			childCount[def.ParentCode]++
		}
		if def.Path != "" {
			if owner, ok := pathOwner[def.Path]; ok {
				problems = append(problems, fmt.Errorf("菜单资源 %s 与 %s 使用相同页面路径 %s", def.Code, owner, def.Path))
			}
			pathOwner[def.Path] = def.Code
		}
	}

	for _, def := range menuResourceDefinitions {
		if def.MenuType == odm_model.MenuTypeGroup && childCount[def.Code] == 0 {
			problems = append(problems, fmt.Errorf("菜单分组 %s 没有子菜单", def.Code))
		}
	}

	for perms := range highRiskButtonPerms {
		if !IsRegisteredPerms(perms) {
			problems = append(problems, fmt.Errorf("高风险按钮 %s 未登记", perms))
		}
	}
	for perms := range restrictedButtonRoles {
		if !IsRegisteredPerms(perms) {
			problems = append(problems, fmt.Errorf("限定角色的按钮 %s 未登记", perms))
		}
	}

	if len(problems) > 0 {
		return errors.Join(problems...)
	}
	return nil
}

// IsRegisteredPerms reports whether a permission identifier belongs to a
// registered button. Route guards use it to refuse unknown identifiers.
func IsRegisteredPerms(perms string) bool {
	def, ok := lookupMenuResourceDefinition(perms)
	return ok && def.MenuType == odm_model.MenuTypeButton && def.Perms == perms
}

// PermsName returns the button name of a permission identifier, or the
// identifier itself when it is unknown.
func PermsName(perms string) string {
	if def, ok := lookupMenuResourceDefinition(perms); ok && def.MenuType == odm_model.MenuTypeButton {
		return def.Name
	}
	return perms
}

// lookupMenuResourceDefinition returns one registered definition by code.
func lookupMenuResourceDefinition(code string) (MenuResourceDefinition, bool) {
	for _, def := range menuResourceDefinitions {
		if def.Code == code {
			return def, true
		}
	}
	return MenuResourceDefinition{}, false
}

func init() {
	// The menu tree mirrors the navigation that exists in this source tree. Only
	// pages with a real route and template are registered; the admin entries are
	// registered as well so the administrator can hand out the management pages.
	registerMenuGroup("business", "业务应用", "octicon-briefcase", "客户、需求、线索、机会点、任务与产品物料等日常业务入口。", 10, MenuNavPrimary)
	registerMenuPage("workbench", "工作台", "business", "/odm", "octicon-home", "odm/index", "个人工作台与待办概览。", 11)
	// The business pages are grouped into top bar dropdowns. Codes and paths stay
	// unchanged, so the stored role grants keep pointing at the same pages.
	registerMenuSubGroup("business_sales", "销售管理", "business", "octicon-organization", "客户、品牌、机会点、线索与订单。", 12)
	registerMenuPage("customer", "客户库", "business_sales", "/odm/customers", "octicon-organization", "odm/customer_list", "客户档案、归属与客户团队。", 13)
	registerMenuPage("brand", "品牌管理", "business_sales", "/odm/brands", "octicon-tag", "odm/brand_list", "客户下属品牌档案。", 14)
	registerMenuPage("project", "机会点管理", "business_sales", "/odm/projects", "octicon-graph", "odm/project_list", "机会点阶段、订单与回款。", 15)
	registerMenuPage("lead", "线索管理", "business_sales", "/odm/leads", "octicon-light-bulb", "odm/lead_list", "销售线索登记与跟进。", 16)
	registerMenuPage("order", "订单管理", "business_sales", "/odm/orders", "octicon-credit-card", "odm/order_list", "查看已有订单及明细入口。", 17)
	registerMenuSubGroup("business_work", "工作事项与任务", "business", "octicon-checklist", "工作事项、工作任务与审批。", 17)
	registerMenuPage("requirement", "工作事项", "business_work", "/odm/work-items", "octicon-checklist", "odm/requirement_list", "工作事项登记、跟进与转化。", 18)
	registerMenuPage("task", "工作任务", "business_work", "/odm/tasks", "octicon-tasklist", "odm/task_list", "工作任务分派与完成情况。", 19)
	registerMenuPage("approvals", "我的审批", "business_work", "/-/approvals", "octicon-verified", "odm/approval_list", "待我审批的节点与我发起的提交。", 20)
	registerMenuSubGroup("business_product", "产品与物料", "business", "octicon-package", "产品、版本、物料、供应商与分类。", 21)
	registerMenuPage("product", "产品库", "business_product", "/odm/products", "octicon-package", "odm/product_list", "产品、版本与研发工作区。", 22)
	registerMenuPage("material", "物料库", "business_product", "/odm/materials", "octicon-stack", "odm/material_list", "物料档案、询价与报价。", 23)
	// Supplier and category master data moved out of the admin area.
	// The category path is not /odm/categories: that prefix routes to products.
	registerMenuPage("supplier", "供应商", "business_product", "/odm/suppliers", "octicon-organization", "odm/supplier_list", "询价与报价使用的供应商档案。", 25)
	registerMenuPage("category", "物料与产品分类", "business_product", "/odm/material-categories", "octicon-list-unordered", "odm/category_list", "产品和物料共用的分类目录与物料负责人；扩展字段在分类 Schema 中配置。", 26)
	// The DingTalk「美源车间」entry is a closed mobile page. It is registered so a
	// role can be granted it; the PLM top bar leaves it out (see TopGroups).
	registerMenuPage(MenuCodeProductionAssistant, "美源车间", "business", ProductionAssistantPath, "octicon-package-dependencies", "odm/workshop/home", "钉钉「美源车间」移动端入口，不在 PLM 导航中显示。", 24)
	registerMenuPage("packing", "装箱管理", "business_work", "/odm/packing", "octicon-package", "odm/packing_management", "查询与维护装箱记录、订单选项和容器容量。", 24)

	registerMenuGroup("personal", "个人中心", "octicon-person", "个人账号相关功能。", 30, MenuNavDropdown)
	registerMenuPage("mail", "邮件管理", "personal", "/user/settings/mail", "octicon-mail", "user/settings/mail", "个人邮箱设置与管理。", 31)

	registerMenuGroup("system", "系统管理", "octicon-gear", "组织、角色、权限、业务配置与系统设置。", 90, MenuNavDropdown)
	registerMenuPage("admin_dashboard", "管理后台", "system", "/-/admin", "octicon-dashboard", "admin/dashboard", "管理后台概览。", 91)
	// The organization user page stays in the admin area at /-/admin/users, but
	// is authorized by the menu grant and its buttons, not adminReq.
	registerMenuPage("admin_users", "组织用户管理", "system", "/-/admin/users", "octicon-people", "admin/odm/organization", "账户、部门与在职状态管理，离职交接。", 92)
	// T33 ORG-04: organization share rules, also in the admin area and
	// authorized by the menu grant like admin_users (sort 93, before admin_roles by code).
	registerMenuPage("admin_org_share", "组织共享规则", "system", "/-/admin/odm/org-shares", "octicon-share-android", "admin/odm/org_shares", "按部门共享业务数据的只读查看范围。", 93)
	registerMenuPage("admin_roles", "角色管理", "system", "/-/admin/odm/roles", "octicon-shield-check", "admin/odm/role_list", "角色、菜单授权与角色成员。", 93)
	registerMenuPage("admin_menus", "菜单资源", "system", "/-/admin/odm/menus", "octicon-list-unordered", "admin/odm/menu_resource_list", "源码注册菜单的同步状态与启停。", 94)
	registerMenuPage("admin_data_rights", "数据权限配置", "system", "/-/admin/odm/data-rights", "octicon-lock", "admin/odm/data_right_list", "业务对象的数据可见范围。", 95)
	registerMenuPage("admin_business_objects", "业务对象注册", "system", "/-/admin/odm/business-objects", "octicon-database", "admin/odm/business_object_list", "源码注册的业务对象清单。", 96)
	registerMenuPage("approval_flow", "审批流程", "system", "/odm/approval-flows", "octicon-checklist", "odm/approval_flow_list", "业务对象新建审批的流程配置。", 98)
	registerMenuPage("admin_approvals", "审批管理", "system", "/-/admin/odm/approvals", "octicon-verified", "admin/odm/approval_list", "审批实例查询与管理员处理。", 99)
	registerMenuPage("admin_config", "系统设置", "system", "/-/admin/config", "octicon-sliders", "admin/config", "站点配置与系统参数。", 97)
	// Business configuration pages moved out of the admin area. They stay in
	// the system group but live under /odm and are authorized by menu and
	// button grants instead of the site administrator flag.
	registerMenuPage("requirement_type", "工作事项类型", "system", "/odm/requirement-types", "octicon-checklist", "odm/requirement_types", "工作事项分类字典与美源配置安装。", 100)
	registerMenuPage("requirement_followup_type", "工作事项跟进类型", "system", "/odm/requirement-followup-types", "octicon-comment-discussion", "odm/requirement_followup_types", "工作事项跟进记录的分类字典。", 101)
	registerMenuPage("task_type", "任务分类", "system", "/odm/task-types", "octicon-tasklist", "odm/task_types", "工作任务分类字典。", 102)
	registerMenuPage("schema", "分类 Schema", "system", "/odm/schemas", "octicon-code-square", "odm/schema_list", "各分类扩展字段的 Schema 版本。", 103)
	registerMenuPage("process_template", "行动项模板", "system", "/odm/process-templates", "octicon-tasklist", "odm/process_template_list", "工作事项分类的行动项模板版本。", 104)
	registerMenuPage("lead_stage", "线索业务阶段", "system", "/odm/lead-stages", "octicon-light-bulb", "odm/lead_stages", "线索阶段与可发起的工作事项分类。", 105)
	registerMenuPage("project_type", "机会点类型", "system", "/odm/project-types", "octicon-graph", "odm/project_types", "机会点分类字典。", 106)
	registerMenuPage("project_stage", "机会点阶段配置", "system", "/odm/project-stages", "octicon-milestone", "odm/project_stages", "机会点阶段、达标条件与推进填写项。", 107)
	registerMenuPage("print_template", "打印模板", "system", "/odm/print-templates", "octicon-file", "odm/print_template_list", "订单确认单等业务单据的打印模板。", 108)
}
