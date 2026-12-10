// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// builtinRoleDefaultMenus is the default menu set of each built-in role. The
// system administrator holds every menu by definition and is not listed;
// custom roles never get defaults. Admin pages are not listed either: they are
// only shown to site administrators.
var builtinRoleDefaultMenus = []struct {
	RoleCode  string
	MenuCodes []string
}{
	{odm_model.RoleCodeEnterpriseAdmin, []string{"workbench", "customer", "brand", "project", "lead", "requirement", "task", "approvals", "product", "material", "supplier", "category", MenuCodeMail,
		"requirement_type", "requirement_followup_type", "task_type", "schema", "process_template", "lead_stage", "project_type", "project_stage", "approval_flow", "print_template", "admin_users", "admin_org_share"}},
	{odm_model.RoleCodeSales, []string{"workbench", "customer", "brand", "project", "lead", "requirement", "task", "approvals", MenuCodeMail}},
	{odm_model.RoleCodeSalesManager, []string{"workbench", "customer", "brand", "project", "lead", "requirement", "task", "approvals", MenuCodeMail}},
	{odm_model.RoleCodeRND, []string{"workbench", "requirement", "task", "approvals", "product", "material"}},
	{odm_model.RoleCodeProductOwner, []string{"workbench", "requirement", "task", "approvals", "product", "material", "supplier", "category"}},
	{odm_model.RoleCodePurchaser, []string{"workbench", "task", "approvals", "material", "supplier"}},
	{odm_model.RoleCodeStaff, []string{"workbench", "task", "approvals"}},
}

// RoleDefaultMenuFill is one built-in role that currently has no menu grant and
// would receive its default menus.
type RoleDefaultMenuFill struct {
	Role  *odm_model.Role
	Menus []*odm_model.MenuResource
}

// RoleDefaultMenuConfigured is one built-in role that already has grants. It is
// left untouched so manual grants and revocations are kept.
type RoleDefaultMenuConfigured struct {
	Role      *odm_model.Role
	MenuCount int64
}

// RoleDefaultMenuPlan is the preview of the default menu fill.
type RoleDefaultMenuPlan struct {
	Fill       []*RoleDefaultMenuFill
	Configured []*RoleDefaultMenuConfigured
	// Notes lists skipped roles and menus: a missing role, or a menu code that is
	// not registered or currently disabled.
	Notes []string
}

// RoleDefaultMenuResult reports what the fill wrote.
type RoleDefaultMenuResult struct {
	Filled  []string
	Skipped []string
}

// PlanRoleDefaultMenus lists which built-in roles have no menu grant at all and
// the default menus each of them would get. It writes nothing.
func PlanRoleDefaultMenus(ctx context.Context) (*RoleDefaultMenuPlan, error) {
	plan := &RoleDefaultMenuPlan{}
	menus := make(map[string]*odm_model.MenuResource, 16)
	menuNoted := make(map[string]bool, 4)

	for _, def := range builtinRoleDefaultMenus {
		role, err := odm_model.GetRoleByCode(ctx, def.RoleCode)
		if err != nil {
			return nil, err
		}
		if role == nil {
			plan.Notes = append(plan.Notes, fmt.Sprintf("内置角色 %s 不存在，已跳过", def.RoleCode))
			continue
		}
		if !role.IsSystem || role.IsBuiltinSystemAdmin() {
			plan.Notes = append(plan.Notes, fmt.Sprintf("角色「%s」不是可补默认菜单的内置角色，已跳过", role.Name))
			continue
		}
		count, err := odm_model.CountRoleMenus(ctx, role.ID)
		if err != nil {
			return nil, err
		}
		if count > 0 {
			plan.Configured = append(plan.Configured, &RoleDefaultMenuConfigured{Role: role, MenuCount: count})
			continue
		}

		fill := &RoleDefaultMenuFill{Role: role}
		for _, code := range def.MenuCodes {
			menu, ok := menus[code]
			if !ok {
				menu, err = odm_model.GetMenuResourceByCode(ctx, code)
				if err != nil {
					return nil, err
				}
				if menu != nil && (!menu.Registered || !menu.Enabled) {
					if !menuNoted[code] {
						plan.Notes = append(plan.Notes, fmt.Sprintf("菜单 %s（%s）未注册或已停用，已跳过", code, menu.Name))
						menuNoted[code] = true
					}
					menu = nil
				}
				menus[code] = menu
			}
			if menu == nil {
				if !menuNoted[code] {
					plan.Notes = append(plan.Notes, fmt.Sprintf("菜单 %s 不存在，已跳过", code))
					menuNoted[code] = true
				}
				continue
			}
			fill.Menus = append(fill.Menus, menu)
		}
		if len(fill.Menus) == 0 {
			plan.Notes = append(plan.Notes, fmt.Sprintf("角色「%s」没有可补的默认菜单，已跳过", role.Name))
			continue
		}
		plan.Fill = append(plan.Fill, fill)
	}
	return plan, nil
}

// ApplyRoleDefaultMenus inserts the default menus of every built-in role that
// has no menu grant. Each role is written in its own transaction, which checks
// again that the role still has no grant; nothing is ever deleted, so roles an
// administrator has configured keep their grants and revocations.
func ApplyRoleDefaultMenus(ctx context.Context, doer *user_model.User) (*RoleDefaultMenuResult, error) {
	plan, err := PlanRoleDefaultMenus(ctx)
	if err != nil {
		return nil, err
	}
	result := &RoleDefaultMenuResult{Skipped: append([]string(nil), plan.Notes...)}

	createdBy := int64(0)
	if doer != nil {
		createdBy = doer.ID
	}

	for _, fill := range plan.Fill {
		role := fill.Role
		written := false
		err := db.WithTx(ctx, func(ctx context.Context) error {
			count, err := odm_model.CountRoleMenus(ctx, role.ID)
			if err != nil {
				return err
			}
			if count > 0 {
				return nil
			}
			rows := make([]*odm_model.RoleMenu, 0, len(fill.Menus))
			for _, menu := range fill.Menus {
				rows = append(rows, &odm_model.RoleMenu{RoleID: role.ID, MenuID: menu.ID, CreatedBy: createdBy})
			}
			if _, err := db.GetEngine(ctx).Insert(rows); err != nil {
				return fmt.Errorf("保存角色菜单失败: %w", err)
			}
			written = true
			return nil
		})
		switch {
		case err != nil:
			result.Skipped = append(result.Skipped, fmt.Sprintf("角色「%s」写入失败：%v", role.Name, err))
		case !written:
			result.Skipped = append(result.Skipped, fmt.Sprintf("角色「%s」已有菜单授权，未改动", role.Name))
		default:
			codes := make([]string, 0, len(fill.Menus))
			for _, menu := range fill.Menus {
				codes = append(codes, menu.Code)
			}
			RecordRoleChange(ctx, doer, role, "default_menus", "menu_codes", codes)
			result.Filled = append(result.Filled, fmt.Sprintf("%s（%d 项）", role.Name, len(fill.Menus)))
		}
	}
	return result, nil
}

// highRiskButtonPerms are the buttons whose action is hard to undo or hands a
// record to someone else. By default only highRiskButtonRoles get them; every
// other button goes to each built-in role that holds the button's page.
var highRiskButtonPerms = map[string]bool{
	"odm:mail:demand-extract":     true,
	"odm:mail:ai-read":            true,
	"odm:mail:lead-recommend":     true,
	"odm:mail:ai-reply":           true,
	"odm:mail:lead-capture":       true,
	"odm:mail:contact-match":      true,
	"odm:lead:delete":             true,
	"odm:task:release":            true,
	"odm:customer:owner-change":   true,
	"odm:lead:owner-change":       true,
	"odm:project:owner-change":    true,
	"odm:admin_users:resign":      true,
	"odm:admin_users:transfer":    true,
	"odm:admin_org_share:manage":  true,
	"odm:product:release-approve": true,
	ProductDevelopmentPermission:  true,
	SchemeDevelopmentPermission:   true,
	"odm:material:album-delete":   true,
	"odm:customer:status":         true,
	"odm:customer:delete":         true,
	"odm:brand:delete":            true,
	"odm:material:delete":         true,
	"odm:supplier:delete":         true,
	// Exports hand a whole customer, lead or order list out of the system;
	// imports write many records at once.
	"odm:customer:export": true,
	"odm:lead:export":     true,
	"odm:order:export":    true,
	"odm:project:export":  true,
	"odm:brand:export":    true,
	"odm:customer:import": true,
	"odm:supplier:import": true,
	"odm:material:import": true,
}

var highRiskButtonRoles = map[string]bool{
	odm_model.RoleCodeEnterpriseAdmin: true,
	odm_model.RoleCodeSalesManager:    true,
	odm_model.RoleCodeProductOwner:    true,
}

// restrictedButtonRoles limits a few ordinary buttons to the listed built-in
// roles instead of every built-in role that holds the page. The role still
// needs the page; the system administrator keeps every button anyway.
var restrictedButtonRoles = map[string]map[string]bool{
	"odm:material:purchase-price":        purchaseButtonRoles,
	"odm:material:status":                purchaseButtonRoles,
	"odm:customer:export":                salesExportButtonRoles,
	"odm:lead:export":                    salesExportButtonRoles,
	"odm:order:export":                   salesExportButtonRoles,
	"odm:project:export":                 salesExportButtonRoles,
	"odm:brand:export":                   salesExportButtonRoles,
	"odm:supplier:export":                purchaseButtonRoles,
	"odm:print_template:add":             enterpriseAdminButtonRoles,
	"odm:print_template:edit":            enterpriseAdminButtonRoles,
	"odm:print_template:status":          enterpriseAdminButtonRoles,
	"odm:print_template:delete":          enterpriseAdminButtonRoles,
	"odm:admin_users:manage":             enterpriseAdminButtonRoles,
	"odm:admin_users:resign":             enterpriseAdminButtonRoles,
	"odm:admin_users:transfer":           enterpriseAdminButtonRoles,
	"odm:admin_users:confirm-department": enterpriseAdminButtonRoles,
	"odm:admin_org_share:manage":         enterpriseAdminButtonRoles,
}

// enterpriseAdminButtonRoles keeps a configuration button to the enterprise
// administrator by default.
var enterpriseAdminButtonRoles = map[string]bool{
	odm_model.RoleCodeEnterpriseAdmin: true,
}

// salesExportButtonRoles get the customer, lead and order exports by default.
var salesExportButtonRoles = map[string]bool{
	odm_model.RoleCodeEnterpriseAdmin: true,
	odm_model.RoleCodeSalesManager:    true,
}

// purchaseButtonRoles are the built-in roles that maintain purchase data.
var purchaseButtonRoles = map[string]bool{
	odm_model.RoleCodeEnterpriseAdmin: true,
	odm_model.RoleCodeProductOwner:    true,
	odm_model.RoleCodePurchaser:       true,
}

// IsHighRiskButton reports whether a button is granted by default only to the
// enterprise administrator, the sales manager and the product owner.
func IsHighRiskButton(perms string) bool {
	return highRiskButtonPerms[perms]
}

// RoleDefaultButtonFill is one built-in role that currently has no button grant
// and would receive the default buttons of the pages it holds.
type RoleDefaultButtonFill struct {
	Role    *odm_model.Role
	Buttons []*RoleDefaultButton
}

// RoleDefaultButton is one button of a fill, with the page it belongs to.
type RoleDefaultButton struct {
	Button   *odm_model.MenuResource
	Page     *odm_model.MenuResource
	HighRisk bool
}

// RoleDefaultButtonConfigured is one built-in role that already has button
// grants. It is left untouched so manual grants and revocations are kept.
type RoleDefaultButtonConfigured struct {
	Role        *odm_model.Role
	ButtonCount int
}

// RoleDefaultButtonPlan is the preview of the default button fill.
type RoleDefaultButtonPlan struct {
	Fill       []*RoleDefaultButtonFill
	Configured []*RoleDefaultButtonConfigured
	Notes      []string
}

// roleButtonCatalog is the button data both the plan and the apply step need.
type roleButtonCatalog struct {
	// buttonIDs holds every button row, usable or not, to count grants.
	buttonIDs map[int64]bool
	// usable lists the registered and enabled buttons in tree order.
	usable []*odm_model.MenuResource
	// pages maps a usable page code to its row.
	pages map[string]*odm_model.MenuResource
}

func loadRoleButtonCatalog(ctx context.Context) (*roleButtonCatalog, error) {
	menus, err := ListMenuResources(ctx)
	if err != nil {
		return nil, err
	}
	catalog := &roleButtonCatalog{
		buttonIDs: make(map[int64]bool, 64),
		usable:    make([]*odm_model.MenuResource, 0, 64),
		pages:     make(map[string]*odm_model.MenuResource, 32),
	}
	for _, menu := range menus {
		usable := menu.Registered && menu.Enabled
		switch {
		case menu.IsButton():
			catalog.buttonIDs[menu.ID] = true
			if usable {
				catalog.usable = append(catalog.usable, menu)
			}
		case menu.IsPage() && usable:
			catalog.pages[menu.Code] = menu
		}
	}
	return catalog, nil
}

// defaultButtons returns the default buttons of a role for the menu ids it
// currently holds: a button needs its page granted, and a high-risk button also
// needs one of the high-risk roles.
func (c *roleButtonCatalog) defaultButtons(roleCode string, granted map[int64]bool) []*RoleDefaultButton {
	buttons := make([]*RoleDefaultButton, 0, len(c.usable))
	for _, button := range c.usable {
		page := c.pages[button.ParentCode]
		if page == nil || !granted[page.ID] {
			continue
		}
		highRisk := IsHighRiskButton(button.Perms)
		if highRisk && !highRiskButtonRoles[roleCode] {
			continue
		}
		if roles, ok := restrictedButtonRoles[button.Perms]; ok && !roles[roleCode] {
			continue
		}
		buttons = append(buttons, &RoleDefaultButton{Button: button, Page: page, HighRisk: highRisk})
	}
	return buttons
}

// roleMenuGrants loads the menu ids a role holds and how many are buttons.
func (c *roleButtonCatalog) roleMenuGrants(ctx context.Context, roleID int64) (map[int64]bool, int, error) {
	ids, err := odm_model.ListRoleMenuIDs(ctx, roleID)
	if err != nil {
		return nil, 0, err
	}
	granted := make(map[int64]bool, len(ids))
	buttonCount := 0
	for _, id := range ids {
		granted[id] = true
		if c.buttonIDs[id] {
			buttonCount++
		}
	}
	return granted, buttonCount, nil
}

// PlanRoleDefaultButtons lists which built-in roles have no button grant at all
// and the default buttons each of them would get from the pages it currently
// holds. It writes nothing.
func PlanRoleDefaultButtons(ctx context.Context) (*RoleDefaultButtonPlan, error) {
	catalog, err := loadRoleButtonCatalog(ctx)
	if err != nil {
		return nil, err
	}
	plan := &RoleDefaultButtonPlan{}
	for _, def := range builtinRoleDefaultMenus {
		role, err := odm_model.GetRoleByCode(ctx, def.RoleCode)
		if err != nil {
			return nil, err
		}
		if role == nil {
			plan.Notes = append(plan.Notes, fmt.Sprintf("内置角色 %s 不存在，已跳过", def.RoleCode))
			continue
		}
		if !role.IsSystem || role.IsBuiltinSystemAdmin() {
			plan.Notes = append(plan.Notes, fmt.Sprintf("角色「%s」不是可补默认按钮的内置角色，已跳过", role.Name))
			continue
		}
		granted, buttonCount, err := catalog.roleMenuGrants(ctx, role.ID)
		if err != nil {
			return nil, err
		}
		if buttonCount > 0 {
			plan.Configured = append(plan.Configured, &RoleDefaultButtonConfigured{Role: role, ButtonCount: buttonCount})
			continue
		}
		if len(granted) == 0 {
			plan.Notes = append(plan.Notes, fmt.Sprintf("角色「%s」还没有任何菜单授权，请先补齐默认菜单", role.Name))
			continue
		}
		buttons := catalog.defaultButtons(role.Code, granted)
		if len(buttons) == 0 {
			plan.Notes = append(plan.Notes, fmt.Sprintf("角色「%s」持有的页面下没有可补的按钮，已跳过", role.Name))
			continue
		}
		plan.Fill = append(plan.Fill, &RoleDefaultButtonFill{Role: role, Buttons: buttons})
	}
	return plan, nil
}

// ApplyRoleDefaultButtons inserts the default buttons of every built-in role
// that has no button grant. Each role is written in its own transaction, which
// checks again that the role still has no button grant and recomputes the
// buttons from the pages it holds at that moment; nothing is ever deleted.
func ApplyRoleDefaultButtons(ctx context.Context, doer *user_model.User) (*RoleDefaultMenuResult, error) {
	plan, err := PlanRoleDefaultButtons(ctx)
	if err != nil {
		return nil, err
	}
	catalog, err := loadRoleButtonCatalog(ctx)
	if err != nil {
		return nil, err
	}
	result := &RoleDefaultMenuResult{Skipped: append([]string(nil), plan.Notes...)}

	createdBy := int64(0)
	if doer != nil {
		createdBy = doer.ID
	}

	for _, fill := range plan.Fill {
		role := fill.Role
		var written []*RoleDefaultButton
		err := db.WithTx(ctx, func(ctx context.Context) error {
			granted, buttonCount, err := catalog.roleMenuGrants(ctx, role.ID)
			if err != nil {
				return err
			}
			if buttonCount > 0 {
				return nil
			}
			buttons := catalog.defaultButtons(role.Code, granted)
			if len(buttons) == 0 {
				return nil
			}
			rows := make([]*odm_model.RoleMenu, 0, len(buttons))
			for _, item := range buttons {
				rows = append(rows, &odm_model.RoleMenu{RoleID: role.ID, MenuID: item.Button.ID, CreatedBy: createdBy})
			}
			if _, err := db.GetEngine(ctx).Insert(rows); err != nil {
				return fmt.Errorf("保存角色按钮授权失败: %w", err)
			}
			written = buttons
			return nil
		})
		switch {
		case err != nil:
			result.Skipped = append(result.Skipped, fmt.Sprintf("角色「%s」写入失败：%v", role.Name, err))
		case len(written) == 0:
			result.Skipped = append(result.Skipped, fmt.Sprintf("角色「%s」已有按钮授权或没有可补的按钮，未改动", role.Name))
		default:
			perms := make([]string, 0, len(written))
			for _, item := range written {
				perms = append(perms, item.Button.Perms)
			}
			RecordRoleChange(ctx, doer, role, "default_buttons", "perms", perms)
			result.Filled = append(result.Filled, fmt.Sprintf("%s（%d 项）", role.Name, len(written)))
		}
	}
	return result, nil
}
