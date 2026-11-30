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
	{odm_model.RoleCodeEnterpriseAdmin, []string{"workbench", "customer", "brand", "project", "lead", "requirement", "task", "approvals", "product", "material", MenuCodeMail}},
	{odm_model.RoleCodeSales, []string{"workbench", "customer", "brand", "project", "lead", "requirement", "task", "approvals", MenuCodeMail}},
	{odm_model.RoleCodeSalesManager, []string{"workbench", "customer", "brand", "project", "lead", "requirement", "task", "approvals", MenuCodeMail}},
	{odm_model.RoleCodeRND, []string{"workbench", "requirement", "task", "approvals", "product", "material"}},
	{odm_model.RoleCodeProductOwner, []string{"workbench", "requirement", "task", "approvals", "product", "material"}},
	{odm_model.RoleCodePurchaser, []string{"workbench", "task", "approvals", "material"}},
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
