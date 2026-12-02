// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
)

// MenuComponentGroup marks a menu row that only groups child menus. It has no
// page of its own, so it can never be the target of a navigation link.
const MenuComponentGroup = "group"

// MenuComponentButton is the component key of a button row. A button has no
// page either; it names one operation on the page that is its parent.
const MenuComponentButton = "button"

// Menu types, following the common RBAC menu table: a group (directory) only
// holds child menus, a page opens a route, a button is one operation on its
// parent page and carries a permission identifier such as odm:project:add.
const (
	MenuTypeGroup  = "group"
	MenuTypePage   = "page"
	MenuTypeButton = "button"
)

// MenuResource is one entry of the source-registered menu tree. Codes, paths and
// component keys come from the source registry; administrators may only switch a
// row on or off, which keeps a registered menu always backed by a real page.
type MenuResource struct {
	ID int64 `xorm:"pk autoincr"`

	Code       string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	Name       string `xorm:"VARCHAR(255) NOT NULL"`
	ParentCode string `xorm:"VARCHAR(100) NOT NULL DEFAULT '' INDEX"`

	// MenuType is group, page or button. Perms is the permission identifier
	// of a button row and equals its code; group and page rows leave it empty.
	MenuType string `xorm:"VARCHAR(10) NOT NULL DEFAULT 'page' INDEX"`
	Perms    string `xorm:"VARCHAR(100) NOT NULL DEFAULT '' INDEX"`

	Path         string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Icon         string `xorm:"VARCHAR(100)"`
	ComponentKey string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`

	Description string `xorm:"VARCHAR(1000)"`

	SortOrder  int  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	Enabled    bool `xorm:"NOT NULL DEFAULT true"`
	Registered bool `xorm:"NOT NULL DEFAULT true INDEX"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (MenuResource) TableName() string {
	return "odm_menu_resource"
}

// IsGroup reports whether the menu is a pure container without a page.
func (m *MenuResource) IsGroup() bool {
	return m.MenuType == MenuTypeGroup
}

// IsPage reports whether the menu opens a page of its own.
func (m *MenuResource) IsPage() bool {
	return m.MenuType == MenuTypePage
}

// IsButton reports whether the menu is an operation on its parent page.
func (m *MenuResource) IsButton() bool {
	return m.MenuType == MenuTypeButton
}

// TypeName returns the display name of the menu type.
func (m *MenuResource) TypeName() string {
	switch m.MenuType {
	case MenuTypeGroup:
		return "分组"
	case MenuTypeButton:
		return "按钮"
	default:
		return "页面"
	}
}

// RoleMenu grants one menu resource to one role.
type RoleMenu struct {
	ID int64 `xorm:"pk autoincr"`

	RoleID int64 `xorm:"NOT NULL UNIQUE(role_menu)"`
	MenuID int64 `xorm:"NOT NULL UNIQUE(role_menu) INDEX"`

	CreatedBy int64 `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
}

func (RoleMenu) TableName() string {
	return "odm_role_menu"
}

func init() {
	db.RegisterModel(new(MenuResource))
	db.RegisterModel(new(RoleMenu))
}

// ListAllMenuResources returns every row, including disabled and unregistered
// ones, ordered by sort order. Used by the admin page and the sync diff.
func ListAllMenuResources(ctx context.Context) ([]*MenuResource, error) {
	items := make([]*MenuResource, 0, 32)
	if err := db.GetEngine(ctx).OrderBy("sort_order ASC, id ASC").Find(&items); err != nil {
		return nil, fmt.Errorf("查询菜单资源失败: %w", err)
	}
	return items, nil
}

// ListUsableMenuResources returns the menus that may be granted or shown: the
// source still registers them and an administrator has not disabled them.
func ListUsableMenuResources(ctx context.Context) ([]*MenuResource, error) {
	items := make([]*MenuResource, 0, 32)
	if err := db.GetEngine(ctx).
		Where("registered = ? AND enabled = ?", true, true).
		OrderBy("sort_order ASC, id ASC").
		Find(&items); err != nil {
		return nil, fmt.Errorf("查询菜单资源失败: %w", err)
	}
	return items, nil
}

func GetMenuResourceByID(ctx context.Context, id int64) (*MenuResource, error) {
	if id <= 0 {
		return nil, nil
	}
	item := new(MenuResource)
	has, err := db.GetEngine(ctx).ID(id).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询菜单资源失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

func GetMenuResourceByCode(ctx context.Context, code string) (*MenuResource, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, nil
	}
	item := new(MenuResource)
	has, err := db.GetEngine(ctx).Where("code = ?", code).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询菜单资源失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// SetMenuResourceEnabled switches one registered menu on or off. A disabled menu
// is no longer shown to any user, but its role grants are kept so re-enabling it
// restores the previous configuration.
func SetMenuResourceEnabled(ctx context.Context, menuID int64, enabled bool) error {
	if _, err := db.GetEngine(ctx).ID(menuID).Cols("enabled", "updated_at").
		Update(&MenuResource{Enabled: enabled, UpdatedAt: time.Now()}); err != nil {
		return fmt.Errorf("更新菜单状态失败: %w", err)
	}
	return nil
}

// ListRoleMenuIDs returns the granted menu IDs of one role.
func ListRoleMenuIDs(ctx context.Context, roleID int64) ([]int64, error) {
	menuIDs := make([]int64, 0, 16)
	if err := db.GetEngine(ctx).Table("odm_role_menu").
		Where("role_id = ?", roleID).
		Cols("menu_id").
		Find(&menuIDs); err != nil {
		return nil, fmt.Errorf("查询角色菜单失败: %w", err)
	}
	return menuIDs, nil
}

// ListGrantedMenuIDsByUser returns the union of menu grants of every enabled
// role of one user. Disabled roles and menus are excluded so a stale grant can
// never leak a page back to the navigation.
func ListGrantedMenuIDsByUser(ctx context.Context, userID int64) ([]int64, error) {
	menuIDs := make([]int64, 0, 32)
	if userID <= 0 {
		return menuIDs, nil
	}
	if err := db.GetEngine(ctx).Table("odm_role_menu").
		Join("INNER", "odm_user_role", "odm_user_role.role_id = odm_role_menu.role_id").
		Join("INNER", "odm_role", "odm_role.id = odm_role_menu.role_id").
		Join("INNER", "odm_menu_resource", "odm_menu_resource.id = odm_role_menu.menu_id").
		Where("odm_user_role.user_id = ?", userID).
		And("odm_role.enabled = ?", true).
		And("odm_menu_resource.enabled = ?", true).
		And("odm_menu_resource.registered = ?", true).
		GroupBy("odm_role_menu.menu_id").
		Cols("odm_role_menu.menu_id").
		Find(&menuIDs); err != nil {
		return nil, fmt.Errorf("查询用户菜单权限失败: %w", err)
	}
	return menuIDs, nil
}

// CountRoleMenus returns how many menus a role currently grants.
func CountRoleMenus(ctx context.Context, roleID int64) (int64, error) {
	count, err := db.GetEngine(ctx).Where("role_id = ?", roleID).Count(new(RoleMenu))
	if err != nil {
		return 0, fmt.Errorf("统计角色菜单失败: %w", err)
	}
	return count, nil
}

// ReplaceRoleMenus makes the given menu IDs the complete grant set of one role.
// Grants of menus that are no longer usable are dropped as well, so a disabled
// or unregistered menu can not be left granted by accident.
func ReplaceRoleMenus(ctx context.Context, roleID int64, menuIDs []int64, createdBy int64) error {
	if roleID <= 0 {
		return fmt.Errorf("角色不能为空")
	}
	wanted := make(map[int64]struct{}, len(menuIDs))
	for _, id := range menuIDs {
		if id > 0 {
			wanted[id] = struct{}{}
		}
	}

	return db.WithTx(ctx, func(ctx context.Context) error {
		current := make([]int64, 0, len(wanted))
		if err := db.GetEngine(ctx).Table("odm_role_menu").Where("role_id = ?", roleID).Cols("menu_id").Find(&current); err != nil {
			return fmt.Errorf("查询角色菜单失败: %w", err)
		}
		currentSet := make(map[int64]struct{}, len(current))
		for _, id := range current {
			currentSet[id] = struct{}{}
		}

		inserts := make([]int64, 0, len(wanted))
		for id := range wanted {
			if _, ok := currentSet[id]; !ok {
				inserts = append(inserts, id)
			}
		}
		if len(inserts) > 0 {
			rows := make([]*RoleMenu, 0, len(inserts))
			for _, id := range inserts {
				rows = append(rows, &RoleMenu{RoleID: roleID, MenuID: id, CreatedBy: createdBy})
			}
			if _, err := db.GetEngine(ctx).Insert(rows); err != nil {
				return fmt.Errorf("保存角色菜单失败: %w", err)
			}
		}

		removals := make([]int64, 0, len(current))
		for _, id := range current {
			if _, ok := wanted[id]; !ok {
				removals = append(removals, id)
			}
		}
		if len(removals) > 0 {
			if _, err := db.GetEngine(ctx).Where("role_id = ?", roleID).In("menu_id", removals).Delete(new(RoleMenu)); err != nil {
				return fmt.Errorf("移除角色菜单失败: %w", err)
			}
		}
		return nil
	})
}
