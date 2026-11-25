// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
)

var (
	// ErrMenuResourceNotFound marks an unknown menu identifier.
	ErrMenuResourceNotFound = errors.New("菜单不存在")
)

// MenuTreeNode is one node of the resolved menu tree. Granted is false for a
// container that is only shown because one of its children is granted: such a
// node never grants the page it points at.
type MenuTreeNode struct {
	*odm_model.MenuResource

	Granted  bool
	Children []*MenuTreeNode
}

// IsContainer reports whether the node only groups child menus.
func (node *MenuTreeNode) IsContainer() bool {
	return node.MenuResource.IsGroup()
}

// IsLink reports whether the node may be opened as a page by the current user.
func (node *MenuTreeNode) IsLink() bool {
	return !node.MenuResource.IsGroup() && node.Granted
}

// RoleMenuNode is one node of the menu tree shown in the role editor. Checked
// mirrors the stored grant, Selectable tells whether the grant may be changed.
type RoleMenuNode struct {
	*odm_model.MenuResource

	Checked    bool
	Selectable bool
	Children   []*RoleMenuNode
}

// MenuVisibility answers whether a menu code may be shown in the navigation of
// one signed-in user. It resolves lazily and only once per request, so pages
// that never render the navigation pay nothing.
type MenuVisibility struct {
	once    sync.Once
	resolve func(context.Context) ([]*MenuTreeNode, error)
	ctx     context.Context
	codes   map[string]bool
	err     error
}

// MenuVisibilityOf builds the visibility view of one account.
func MenuVisibilityOf(ctx context.Context, doer *user_model.User) *MenuVisibility {
	return &MenuVisibility{
		ctx: ctx,
		resolve: func(ctx context.Context) ([]*MenuTreeNode, error) {
			return ResolveUserMenuTree(ctx, doer)
		},
	}
}

func (v *MenuVisibility) load() {
	v.once.Do(func() {
		tree, err := v.resolve(v.ctx)
		if err != nil {
			// Hiding the whole navigation on a failed lookup would look like a
			// permission change, so the failure only falls back to showing it. The
			// page level authorization is not affected.
			v.err = err
			log.Error("解析用户菜单失败: %v", err)
			return
		}
		codes := make(map[string]bool, 32)
		var walk func(nodes []*MenuTreeNode)
		walk = func(nodes []*MenuTreeNode) {
			for _, node := range nodes {
				codes[node.Code] = true
				walk(node.Children)
			}
		}
		walk(tree)
		v.codes = codes
	})
}

// IsVisible reports whether the menu code belongs to the navigation of the user.
// A nil view (no signed-in user, no data prepared) shows everything, because that
// case is decided by the page itself.
func (v *MenuVisibility) IsVisible(code string) bool {
	if v == nil {
		return true
	}
	v.load()
	if v.err != nil {
		return true
	}
	return v.codes[code]
}

// IsSystemAdministrator reports whether the account is the system administrator.
// Two paths lead there: the Gitea site administrator flag, and the built-in
// system administrator role assigned on the role page. Both keep complete menu
// access and complete business data access.
func IsSystemAdministrator(ctx context.Context, doer *user_model.User) (bool, error) {
	if doer == nil || doer.ID <= 0 {
		return false, nil
	}
	if doer.IsAdmin {
		return true, nil
	}
	return odm_model.UserHoldsRoleCode(ctx, doer.ID, odm_model.RoleCodeSystemAdmin)
}

// ResolveUserMenuTree returns the menus the user may open, already shaped as a
// tree. Rules:
//   - only registered and enabled menus are considered at all;
//   - a menu is granted when the user holds an enabled role that grants it, or
//     when the user is the system administrator;
//   - a granted child keeps its ancestors visible as containers so the path to
//     the page exists, but an ancestor that was not granted itself never grants
//     its own page or its other children.
func ResolveUserMenuTree(ctx context.Context, doer *user_model.User) ([]*MenuTreeNode, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, nil
	}

	usable, err := odm_model.ListUsableMenuResources(ctx)
	if err != nil {
		return nil, err
	}

	fullAccess, err := IsSystemAdministrator(ctx, doer)
	if err != nil {
		return nil, err
	}

	granted := map[int64]bool{}
	if !fullAccess {
		menuIDs, err := odm_model.ListGrantedMenuIDsByUser(ctx, doer.ID)
		if err != nil {
			return nil, err
		}
		for _, id := range menuIDs {
			granted[id] = true
		}
	}

	tree := buildMenuTree(usable)
	return filterMenuTree(tree, func(node *MenuTreeNode) (bool, bool) {
		if fullAccess {
			return true, true
		}
		return granted[node.ID], granted[node.ID]
	}), nil
}

// RoleMenuTree returns the complete registered menu tree with the stored grants
// of one role. A role that is the built-in system administrator keeps every menu
// by definition, so all of its boxes are checked and locked.
func RoleMenuTree(ctx context.Context, roleID int64) ([]*RoleMenuNode, bool, error) {
	role, err := odm_model.GetRoleByID(ctx, roleID)
	if err != nil {
		return nil, false, err
	}
	if role == nil {
		return nil, false, ErrRoleNotFound
	}

	menus, err := odm_model.ListAllMenuResources(ctx)
	if err != nil {
		return nil, false, err
	}

	locked := role.IsBuiltinSystemAdmin()
	granted := map[int64]bool{}
	if !locked {
		menuIDs, err := odm_model.ListRoleMenuIDs(ctx, roleID)
		if err != nil {
			return nil, false, err
		}
		for _, id := range menuIDs {
			granted[id] = true
		}
	}

	registered := make([]*odm_model.MenuResource, 0, len(menus))
	for _, menu := range menus {
		if !menu.Registered {
			continue
		}
		registered = append(registered, menu)
	}

	nodes := buildMenuTree(registered)
	converted := convertRoleMenuTree(nodes, func(menu *odm_model.MenuResource) (bool, bool) {
		if locked {
			return true, false
		}
		return granted[menu.ID], menu.Enabled
	})
	return converted, locked, nil
}

// UpdateRoleMenus replaces the menu grants of one role. A grant is only accepted
// for a menu that is currently registered and enabled; the built-in system
// administrator role always keeps everything, so its grants are never rewritten.
func UpdateRoleMenus(ctx context.Context, doer *user_model.User, roleID int64, menuIDs []int64) error {
	role, err := odm_model.GetRoleByID(ctx, roleID)
	if err != nil {
		return err
	}
	if role == nil {
		return ErrRoleNotFound
	}
	if role.IsBuiltinSystemAdmin() {
		return ErrRoleMenuReadOnly
	}

	valid := make(map[int64]bool, len(menuIDs))
	if len(menuIDs) > 0 {
		// Only menus registered by the source may be granted. A menu that is
		// currently disabled can keep an existing grant but grants nothing until it
		// is enabled again, so the save keeps it instead of silently dropping it.
		menus, err := odm_model.ListAllMenuResources(ctx)
		if err != nil {
			return err
		}
		for _, menu := range menus {
			if menu.Registered {
				valid[menu.ID] = true
			}
		}
		for _, id := range menuIDs {
			if id > 0 && !valid[id] {
				return fmt.Errorf("菜单 %d 不可授权：它已不再由源码注册", id)
			}
		}
	}

	createdBy := int64(0)
	if doer != nil {
		createdBy = doer.ID
	}
	return odm_model.ReplaceRoleMenus(ctx, roleID, menuIDs, createdBy)
}

// buildMenuTree turns a flat, ordered menu list into a tree. A menu whose parent
// is missing from the list becomes a root, so a partially stored tree can still
// be rendered instead of disappearing.
func buildMenuTree(menus []*odm_model.MenuResource) []*MenuTreeNode {
	byCode := make(map[string]*MenuTreeNode, len(menus))
	ordered := make([]*odm_model.MenuResource, len(menus))
	copy(ordered, menus)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].SortOrder != ordered[j].SortOrder {
			return ordered[i].SortOrder < ordered[j].SortOrder
		}
		return ordered[i].ID < ordered[j].ID
	})

	nodes := make([]*MenuTreeNode, 0, len(ordered))
	for _, menu := range ordered {
		node := &MenuTreeNode{MenuResource: menu}
		byCode[menu.Code] = node
		nodes = append(nodes, node)
	}

	roots := make([]*MenuTreeNode, 0, 3)
	for _, node := range nodes {
		if node.ParentCode == "" {
			roots = append(roots, node)
			continue
		}
		parent, ok := byCode[node.ParentCode]
		if !ok || parent == node {
			roots = append(roots, node)
			continue
		}
		parent.Children = append(parent.Children, node)
	}
	return roots
}

// filterMenuTree keeps the nodes accepted by decide and the containers that still
// have a visible child. decide returns (visible, granted).
func filterMenuTree(nodes []*MenuTreeNode, decide func(*MenuTreeNode) (bool, bool)) []*MenuTreeNode {
	kept := make([]*MenuTreeNode, 0, len(nodes))
	for _, node := range nodes {
		visible, granted := decide(node)
		children := filterMenuTree(node.Children, decide)
		node.Children = children
		node.Granted = granted
		if visible || len(children) > 0 {
			kept = append(kept, node)
		}
	}
	return kept
}

func convertRoleMenuTree(nodes []*MenuTreeNode, decide func(*odm_model.MenuResource) (bool, bool)) []*RoleMenuNode {
	converted := make([]*RoleMenuNode, 0, len(nodes))
	for _, node := range nodes {
		checked, selectable := decide(node.MenuResource)
		converted = append(converted, &RoleMenuNode{
			MenuResource: node.MenuResource,
			Checked:      checked,
			Selectable:   selectable,
			Children:     convertRoleMenuTree(node.Children, decide),
		})
	}
	return converted
}
