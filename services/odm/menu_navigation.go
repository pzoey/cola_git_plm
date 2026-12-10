// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"sync"

	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
)

// Navigation presentation of a root menu group.
//
// A primary group lists its children directly in the top bar, a dropdown group
// collapses them into one menu. The flag lives in the source registry and is not
// stored in the database: it describes how the shipped navigation looks, while
// the database owns which menus a role may use.
const (
	MenuNavPrimary  = "primary"
	MenuNavDropdown = "dropdown"
)

// MenuCodeWorkbench is the home menu. Its path is the /odm entry, so the site
// logo already renders it and it is not repeated as a navigation item.
const MenuCodeWorkbench = "workbench"

// MenuCodeMail is the personal mail page. It is reached from the avatar menu,
// so the top navigation leaves it out; its grant and route guard are unchanged.
const MenuCodeMail = "mail"

// MenuCodeProductionAssistant is the「美源车间」mobile entry opened from the
// DingTalk workbench (T22). It is granted like any other page but never listed
// in the PLM navigation: the page has its own closed mobile layout.
const MenuCodeProductionAssistant = "production_assistant"

// ProductionAssistantPath is the page path of the「美源车间」entry.
const ProductionAssistantPath = "/odm/production-assistant"

// IsProductionAssistantPath reports whether a request path is the「美源车间」
// page or below it. The configured sub URL is ignored.
func IsProductionAssistantPath(requestPath string) bool {
	return menuPathCovers(trimMenuAppSubURL(requestPath), ProductionAssistantPath)
}

// adminMenuPathPrefix marks the menus whose pages live in the Gitea admin area.
// Those pages keep their own site administrator check, so the menu guard never
// decides them and the navigation only lists them for a site administrator.
const adminMenuPathPrefix = "/-/admin"

// MenuName returns the display name of one menu code, or an empty string for an
// unknown code. Used when a refusal page has to name the menu it refused.
func MenuName(code string) string {
	if def, ok := lookupMenuResourceDefinition(code); ok {
		return def.Name
	}
	return ""
}

// MenuNameForPath returns the menu name that owns a request path.
func MenuNameForPath(requestPath string) string {
	return MenuName(MenuCodeForPath(requestPath))
}

// NavigationNode is one entry of the navigation of the current account, already
// filtered by its grants: a node exists only if the account may open it, and a
// group exists only if at least one child survived.
type NavigationNode struct {
	Code         string `json:"code"`
	Name         string `json:"name"`
	Path         string `json:"path"`
	Icon         string `json:"icon"`
	ComponentKey string `json:"component_key"`
	Description  string `json:"description"`
	SortOrder    int    `json:"sort_order"`
	IsGroup      bool   `json:"is_group"`
	// Presentation is only meaningful for groups: primary or dropdown.
	Presentation string `json:"presentation,omitempty"`
	// Active is true for the page of the current request and for the groups
	// that contain it, so a detail page keeps its parent entry highlighted.
	Active   bool              `json:"active"`
	Children []*NavigationNode `json:"children,omitempty"`
}

// HasPage reports whether the node opens a page of its own.
func (n *NavigationNode) HasPage() bool {
	return n != nil && !n.IsGroup && n.Path != ""
}

// Navigation is the menu and route view of one account for one request.
//
// It is rebuilt for every request instead of being cached, so a role change or a
// menu being switched off takes effect on the next request. The tree is resolved
// lazily and at most once: requests that never render a navigation and never hit
// a menu-managed page do not query the menu tables at all.
type Navigation struct {
	Groups     []*NavigationNode `json:"groups"`
	ActiveCode string            `json:"active_code"`
	HomePath   string            `json:"home_path"`
	SignedOut  bool              `json:"signed_out"`
	ResolveErr error             `json:"-"`

	once    sync.Once
	resolve func() ([]*MenuTreeNode, bool)
	codes   map[string]bool
	perms   map[string]bool
}

// BuildNavigation prepares the navigation of one account for one request path.
// The path is only used to mark the active entry; it can never widen the result,
// because the tree comes from the account's roles alone.
func BuildNavigation(ctx context.Context, doer *user_model.User, requestPath string) *Navigation {
	nav := &Navigation{
		ActiveCode: MenuCodeForPath(requestPath),
		codes:      map[string]bool{},
	}
	if doer == nil || doer.ID <= 0 {
		nav.SignedOut = true
		return nav
	}

	nav.resolve = func() ([]*MenuTreeNode, bool) {
		access, err := resolveUserMenuAccess(ctx, doer)
		if err != nil {
			nav.ResolveErr = err
			log.Error("解析用户菜单失败: %v", err)
			return nil, false
		}
		nav.perms = access.Perms
		return access.Tree, doer.IsAdmin
	}
	return nav
}

// Load resolves the menu tree. It is idempotent, so rendering, the route guard
// and a JSON response can share one resolution.
func (n *Navigation) Load() {
	if n == nil {
		return
	}
	n.once.Do(func() {
		if n.resolve == nil || n.SignedOut {
			return
		}
		tree, isSiteAdmin := n.resolve()
		if n.ResolveErr != nil {
			return
		}
		n.Groups = buildNavigationNodes(tree, isSiteAdmin, n.ActiveCode, n.codes)
		n.HomePath = navigationHomePath(n.Groups)
	})
}

// Can reports whether the account may open the page of one menu code. A code
// that is unknown to the navigation is never allowed, so a page can not be
// opened through a menu the account does not hold.
func (n *Navigation) Can(code string) bool {
	if n == nil || n.SignedOut {
		return true
	}
	n.Load()
	if n.ResolveErr != nil {
		return false
	}
	return n.codes[code]
}

// HasPerm reports whether the account holds one button permission, for
// example odm:project:add. It refuses when the account is signed out or the
// lookup failed, so a broken lookup hides operations instead of showing them.
// It is checked together with the business conditions of the page, never
// instead of them.
func (n *Navigation) HasPerm(perms string) bool {
	if n == nil || n.SignedOut {
		return false
	}
	n.Load()
	if n.ResolveErr != nil {
		return false
	}
	return n.perms[perms]
}

// TopGroups returns the groups for the top navigation: the same tree as Groups
// without the pages that live in the avatar menu, and without groups left
// empty by that. Groups itself is not changed.
func (n *Navigation) TopGroups() []*NavigationNode {
	if n == nil {
		return nil
	}
	n.Load()
	return withoutAvatarMenuNodes(n.Groups)
}

// SideGroup returns the group that owns the current page, for the left side
// menu (T16). A sub group of a primary root group qualifies, so the workbench
// (a direct child of「业务应用」), the mail page and the「美源车间」entry never
// get a side menu. The「系统管理」dropdown is the exception: its pages under
// /odm (not /-/admin, which already use the admin layout sidebar) also get
// this side menu, with the current page marked Active. It returns nil when
// the current page is not inside such a group or the account holds no page of
// it. The children are already filtered by the grants.
func (n *Navigation) SideGroup() *NavigationNode {
	if n == nil || n.ActiveCode == "" {
		return nil
	}
	for _, root := range n.TopGroups() {
		if root.Presentation != MenuNavPrimary {
			if root.Code == "system" && root.Active && !navigationActivePageIsAdminPath(root) {
				return root
			}
			continue
		}
		for _, child := range root.Children {
			if child.IsGroup && child.Active {
				return child
			}
		}
	}
	return nil
}

// navigationActivePageIsAdminPath reports whether the highlighted page of this
// group lives under /-/admin and therefore already has the admin sidebar.
func navigationActivePageIsAdminPath(group *NavigationNode) bool {
	var walk func(nodes []*NavigationNode) bool
	walk = func(nodes []*NavigationNode) bool {
		for _, node := range nodes {
			if node == nil {
				continue
			}
			if !node.IsGroup && node.Active && isAdminMenuPath(node.Path) {
				return true
			}
			if walk(node.Children) {
				return true
			}
		}
		return false
	}
	return group != nil && walk(group.Children)
}

// IsActive reports whether the current request belongs to the menu code.
func (n *Navigation) IsActive(code string) bool {
	return n != nil && code != "" && n.ActiveCode == code
}

func withoutAvatarMenuNodes(nodes []*NavigationNode) []*NavigationNode {
	kept := make([]*NavigationNode, 0, len(nodes))
	for _, node := range nodes {
		if node.Code == MenuCodeMail || node.Code == MenuCodeProductionAssistant {
			continue
		}
		if !node.IsGroup {
			kept = append(kept, node)
			continue
		}
		children := withoutAvatarMenuNodes(node.Children)
		if len(children) == 0 {
			continue
		}
		copied := *node
		copied.Children = children
		copied.Active = hasActiveNode(children)
		kept = append(kept, &copied)
	}
	return kept
}

// HasLinks reports whether the navigation exposes at least one page.
func (n *Navigation) HasLinks() bool {
	if n == nil {
		return false
	}
	n.Load()
	// Business pages sit inside sub groups, so the check walks the whole tree.
	return navigationHomePath(n.Groups) != ""
}

// buildNavigationNodes converts the granted menu tree into the navigation view.
// A site administrator keeps every menu; everybody else sees exactly what the
// enabled roles grant.
func buildNavigationNodes(nodes []*MenuTreeNode, isSiteAdmin bool, activeCode string, codes map[string]bool) []*NavigationNode {
	converted := make([]*NavigationNode, 0, len(nodes))
	for _, node := range nodes {
		if hideAdminMenuFromNonSiteAdmin(node, isSiteAdmin) {
			// Other /-/admin pages keep their own site administrator check;
			// listing them for anyone else would only produce dead links.
			// admin_users and admin_org_share are the exceptions: they live
			// in the admin area but are authorized by the menu grant.
			continue
		}

		item := &NavigationNode{
			Code:         node.Code,
			Name:         node.Name,
			Path:         node.Path,
			Icon:         node.Icon,
			ComponentKey: node.ComponentKey,
			Description:  node.Description,
			SortOrder:    node.SortOrder,
			IsGroup:      node.IsGroup(),
		}

		if item.IsGroup {
			item.Presentation = menuGroupPresentation(node.Code)
			item.Children = buildNavigationNodes(node.Children, isSiteAdmin, activeCode, codes)
			if len(item.Children) == 0 {
				continue
			}
			item.Active = hasActiveNode(item.Children)
		} else {
			if !node.Granted {
				continue
			}
			codes[node.Code] = true
			item.Active = node.Code == activeCode
		}
		converted = append(converted, item)
	}
	return converted
}

func hasActiveNode(nodes []*NavigationNode) bool {
	for _, node := range nodes {
		if node == nil {
			continue
		}
		if node.Active || hasActiveNode(node.Children) {
			return true
		}
	}
	return false
}

// navigationHomePath picks the landing page of the account: the workbench when
// it is granted, otherwise the first page in configuration order.
func navigationHomePath(groups []*NavigationNode) string {
	firstPage, workbench := "", ""
	var walk func(nodes []*NavigationNode)
	walk = func(nodes []*NavigationNode) {
		for _, node := range nodes {
			if node.IsGroup {
				walk(node.Children)
				continue
			}
			if !node.HasPage() {
				continue
			}
			if firstPage == "" {
				firstPage = node.Path
			}
			if node.Code == MenuCodeWorkbench {
				workbench = node.Path
			}
		}
	}
	walk(groups)
	if workbench != "" {
		return workbench
	}
	return firstPage
}

// menuGroupPresentation returns how a group is rendered in the navigation.
func menuGroupPresentation(code string) string {
	if def, ok := lookupMenuResourceDefinition(code); ok && def.Presentation != "" {
		return def.Presentation
	}
	return MenuNavDropdown
}

func hideAdminMenuFromNonSiteAdmin(node *MenuTreeNode, isSiteAdmin bool) bool {
	if isSiteAdmin || node == nil || !isAdminMenuPath(node.Path) {
		return false
	}
	return node.Code != "admin_users" && node.Code != "admin_org_share"
}

func isAdminMenuPath(path string) bool {
	return path == adminMenuPathPrefix || len(path) > len(adminMenuPathPrefix) && path[:len(adminMenuPathPrefix)+1] == adminMenuPathPrefix+"/"
}
