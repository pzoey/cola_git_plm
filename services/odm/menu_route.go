// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"strings"

	"gitea.dev/modules/setting"
)

// menuRouteAlias maps a request path prefix that is not a menu page itself but
// belongs to one, so the route guard can treat it like the page it serves. Each
// entry is a real route of the source tree; nothing is opened that the page
// itself does not already do.
var menuRouteAliases = []struct {
	Prefix string
	Code   string
}{
	// Attribute helper used by the product forms.
	{"/odm/categories/", "product"},
	// Material inquiry pages and attachment downloads belong to the material page.
	{"/odm/inquiries/", "material"},
	{"/odm/material-files/", "material"},
	// T21: album thumbnails and previews are shown in pickers on product,
	// workspace, inquiry and requirement pages. The empty code keeps them out
	// of the menu guard (and off the /odm workbench); the handlers check the
	// material's data permission on every request.
	{"/odm/material-media/", ""},
	// The design preview pages are part of the workbench.
	{"/odm/demo", MenuCodeWorkbench},
	// The work item menu path is /odm/work-items; keep the previous
	// /odm/requirements routes inside the same guard and highlight.
	{"/odm/requirements", "requirement"},
	{"/odm/requirements/", "requirement"},
	// Organization user data and the DingTalk enabled-only settings live next
	// to the page in the admin area, but not under /-/admin/users itself.
	{"/-/admin/odm/organization", "admin_users"},
}

// MenuCodeForPath returns the menu code that owns a request path, or an empty
// string when the path is not menu-managed.
//
// The mapping comes from the source menu registry, never from the request: a
// client can not claim a page by sending a different parameter, and a route
// without a registered menu stays outside the menu guard. The longest matching
// page path wins, so /odm/products/{id}/edit belongs to the product page and not
// to the /odm workbench.
func MenuCodeForPath(requestPath string) string {
	requestPath = trimMenuAppSubURL(requestPath)
	if requestPath == "" || requestPath == "/" {
		return ""
	}

	code, matchedLen := "", 0
	for _, def := range ListMenuResourceDefinitions() {
		if def.Path == "" {
			continue
		}
		if !menuPathCovers(requestPath, def.Path) {
			continue
		}
		if len(def.Path) > matchedLen {
			code, matchedLen = def.Code, len(def.Path)
		}
	}
	for _, alias := range menuRouteAliases {
		if !strings.HasPrefix(requestPath, alias.Prefix) {
			continue
		}
		if len(alias.Prefix) > matchedLen {
			code, matchedLen = alias.Code, len(alias.Prefix)
		}
	}
	return code
}

// trimMenuAppSubURL removes the configured sub URL and a trailing slash so the
// stored menu paths (which never carry the sub URL) can be compared directly.
func trimMenuAppSubURL(requestPath string) string {
	path := strings.TrimSpace(requestPath)
	if sub := strings.TrimSuffix(setting.AppSubURL, "/"); sub != "" {
		if path == sub {
			return "/"
		}
		if strings.HasPrefix(path, sub+"/") {
			path = strings.TrimPrefix(path, sub)
		}
	}
	if len(path) > 1 {
		path = strings.TrimSuffix(path, "/")
	}
	return path
}

// menuPathCovers reports whether a request path is the menu page or below it.
// The comparison is done per path segment so /odm/products never matches
// /odm/products-archive.
func menuPathCovers(requestPath, menuPath string) bool {
	return requestPath == menuPath || strings.HasPrefix(requestPath, menuPath+"/")
}
