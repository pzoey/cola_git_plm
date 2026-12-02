// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"
	"strings"

	"gitea.dev/modules/httplib"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const tplMenuNoAccess = "odm/no_access"

// odmSidebarCookie keeps the collapsed or expanded state of the business side
// menu (T16). It is read here so the first paint already has the right width;
// the toggle in base/odm_sidebar writes it without reloading the page.
const odmSidebarCookie = "odm_sidebar"

// publishSideMenu hands the side menu group of the current page to base/head
// and base/footer, which wrap the page in the side menu layout. Pages outside
// a side-menu group (workbench, /-/admin, mail,「美源车间」) get nothing; the
// 「系统管理」pages under /odm use the same side menu as the business groups.
func publishSideMenu(ctx *context.Context, nav *odm_service.Navigation) {
	side := nav.SideGroup()
	if side == nil {
		return
	}
	ctx.Data["ODMSideGroup"] = side
	ctx.Data["ODMSidebarCollapsed"] = ctx.GetSiteCookie(odmSidebarCookie) == "collapsed"
}

const odmAdminSidebarCookie = "odm_admin_sidebar"

func isAdminSitePath(path string) bool {
	path = strings.TrimPrefix(path, setting.AppSubURL)
	return path == "/-/admin" || strings.HasPrefix(path, "/-/admin/")
}

// publishAdminSidebar lets the admin layout reuse the front-end side menu look
// and remember its own collapsed state, separate from the business sidebar.
func publishAdminSidebar(ctx *context.Context) {
	ctx.Data["ODMAdminPage"] = true
	ctx.Data["ODMAdminSidebarCollapsed"] = ctx.GetSiteCookie(odmAdminSidebarCookie) == "collapsed"
}

// hideSideMenu removes the business side menu from a page that keeps its own
// full width working layout, such as the engineering change workspace.
func hideSideMenu(ctx *context.Context) {
	delete(ctx.Data, "ODMSideGroup")
	delete(ctx.Data, "ODMSidebarCollapsed")
}

// MenuNavigation resolves the menu tree of the signed-in user for this request,
// publishes it to the templates and enforces the page level menu rule.
//
// Two separate things happen here and they must not be confused:
//   - the navigation is a display concern, it only lists the pages the account
//     may open;
//   - the route guard refuses a page the account has no menu for, so typing the
//     URL of a hidden page does not open it either.
//
// Neither of them replaces the data authorization of the page itself: a granted
// page still filters every object it shows.
func MenuNavigation(ctx *context.Context) {
	nav := odm_service.BuildNavigation(ctx, ctx.Doer, ctx.Req.URL.Path)
	ctx.Data["MenuNav"] = nav

	if nav.SignedOut {
		return
	}

	// Asset and API requests that are not part of a menu page do not need the
	// tree; only a rendered page and a menu-managed route do.
	if !httplib.ClientAcceptHTML(ctx.Req) && nav.ActiveCode == "" {
		return
	}
	nav.Load()
	publishThemeMenu(ctx)

	if isAdminSitePath(ctx.Req.URL.Path) {
		publishAdminSidebar(ctx)
	}

	if nav.ActiveCode == "" {
		return
	}

	// A role or menu change must reach the browser on the next request, so a
	// page rendered under an older grant is never reused from a cache.
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")

	// The「美源车间」pages answer a refusal with their own closed mobile page,
	// never with the PLM no-access page or a redirect into the PLM workbench.
	if nav.ActiveCode == odm_service.MenuCodeProductionAssistant {
		return
	}

	if nav.ResolveErr != nil {
		ctx.ServerErrorAuto(nav.ResolveErr)
		return
	}
	if nav.Can(nav.ActiveCode) {
		publishSideMenu(ctx, nav)
		return
	}

	// The workbench is the home page: an account without it still lands on the
	// first page it may open. The target is always a granted page, so the
	// redirect can not loop back into this branch.
	if nav.ActiveCode == odm_service.MenuCodeWorkbench && nav.HomePath != "" {
		ctx.Redirect(setting.AppSubURL+nav.HomePath, http.StatusFound)
		return
	}

	renderMenuNoAccess(ctx, nav.ActiveCode)
}

// renderMenuNoAccess answers a refused page. A browser gets the shared no-access
// page with the granted entries as shortcuts; a script gets a plain error so its
// fetch handler can show it on the spot.
func renderMenuNoAccess(ctx *context.Context, code string) {
	name := odm_service.MenuName(code)
	if name == "" {
		name = code
	}

	if !httplib.ClientAcceptHTML(ctx.Req) {
		ctx.JSON(http.StatusForbidden, map[string]any{
			"errorMessage": "无访问权限：" + name,
			"renderFormat": "text",
		})
		return
	}

	ctx.Data["Title"] = "无访问权限"
	ctx.Data["NoAccessMenuName"] = name
	ctx.HTML(http.StatusForbidden, tplMenuNoAccess)
}
