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
	if def.Path == "" && def.ComponentKey != odm_model.MenuComponentGroup {
		menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("菜单资源 %s 没有页面路径，组件标识必须是 %s", def.Code, odm_model.MenuComponentGroup))
		return
	}
	if def.Path != "" && def.ComponentKey == odm_model.MenuComponentGroup {
		menuRegistryErrors = append(menuRegistryErrors, fmt.Errorf("菜单资源 %s 有页面路径，不能声明为分组", def.Code))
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
		if def.ParentCode != "" {
			parent, ok := byCode[def.ParentCode]
			if !ok {
				problems = append(problems, fmt.Errorf("菜单资源 %s 的上级 %s 未注册", def.Code, def.ParentCode))
				continue
			}
			if parent.ComponentKey != odm_model.MenuComponentGroup {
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
		if def.ComponentKey == odm_model.MenuComponentGroup && childCount[def.Code] == 0 {
			problems = append(problems, fmt.Errorf("菜单分组 %s 没有子菜单", def.Code))
		}
	}

	if len(problems) > 0 {
		return errors.Join(problems...)
	}
	return nil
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
	registerMenuSubGroup("business_product", "产品与物料", "business", "octicon-package", "产品、版本与物料。", 21)
	registerMenuPage("product", "产品库", "business_product", "/odm/products", "octicon-package", "odm/product_list", "产品、版本与研发工作区。", 22)
	registerMenuPage("material", "物料库", "business_product", "/odm/materials", "octicon-stack", "odm/material_list", "物料档案、询价与报价。", 23)
	// The DingTalk「美源车间」entry is a closed mobile page. It is registered so a
	// role can be granted it; the PLM top bar leaves it out (see TopGroups).
	registerMenuPage(MenuCodeProductionAssistant, "美源车间", "business", ProductionAssistantPath, "octicon-package-dependencies", "odm/workshop/home", "钉钉「美源车间」移动端入口，不在 PLM 导航中显示。", 24)

	registerMenuGroup("personal", "个人中心", "octicon-person", "个人账号相关功能。", 30, MenuNavDropdown)
	registerMenuPage("mail", "邮件管理", "personal", "/user/settings/mail", "octicon-mail", "user/settings/mail", "个人邮箱设置与管理。", 31)

	registerMenuGroup("system", "系统管理", "octicon-gear", "组织、角色、权限与系统设置。", 90, MenuNavDropdown)
	registerMenuPage("admin_dashboard", "管理后台", "system", "/-/admin", "octicon-dashboard", "admin/dashboard", "管理后台概览。", 91)
	registerMenuPage("admin_users", "组织用户管理", "system", "/-/admin/users", "octicon-people", "admin/odm/organization", "账户、部门与在职状态管理。", 92)
	registerMenuPage("admin_roles", "角色管理", "system", "/-/admin/odm/roles", "octicon-shield-check", "admin/odm/role_list", "角色、菜单授权与角色成员。", 93)
	registerMenuPage("admin_menus", "菜单资源", "system", "/-/admin/odm/menus", "octicon-list-unordered", "admin/odm/menu_resource_list", "源码注册菜单的同步状态与启停。", 94)
	registerMenuPage("admin_data_rights", "数据权限配置", "system", "/-/admin/odm/data-rights", "octicon-lock", "admin/odm/data_right_list", "业务对象的数据可见范围。", 95)
	registerMenuPage("admin_business_objects", "业务对象注册", "system", "/-/admin/odm/business-objects", "octicon-database", "admin/odm/business_object_list", "源码注册的业务对象清单。", 96)
	registerMenuPage("admin_approval_flows", "审批流程", "system", "/-/admin/odm/approvals/flows", "octicon-checklist", "admin/odm/approval_flow_list", "业务对象新建审批的流程配置。", 98)
	registerMenuPage("admin_approvals", "审批管理", "system", "/-/admin/odm/approvals", "octicon-verified", "admin/odm/approval_list", "审批实例查询与管理员处理。", 99)
	registerMenuPage("admin_config", "系统设置", "system", "/-/admin/config", "octicon-sliders", "admin/config", "站点配置与系统参数。", 97)
}
