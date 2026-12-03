// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v1

import (
	"net/http"

	webctx "gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// colaMenuPage is one flat entry of the authorized navigation, for clients that
// render their own menu instead of the tree.
type colaMenuPage struct {
	Code         string `json:"code"`
	Name         string `json:"name"`
	Path         string `json:"path"`
	GroupCode    string `json:"group_code"`
	GroupName    string `json:"group_name"`
	ComponentKey string `json:"component_key"`
	SortOrder    int    `json:"sort_order"`
}

// colaMenus returns the navigation of the token owner: the granted menu tree, the
// pages it may open and its landing page.
//
// The tree is resolved from the token identity alone, so no request parameter can
// widen it. It is also not a data permission: a granted page still filters every
// object it returns.
func colaMenus(ctx *webctx.APIContext) {
	nav := odm_service.BuildNavigation(ctx, ctx.Doer, "")
	nav.Load()
	if nav.ResolveErr != nil {
		ctx.APIErrorInternal(nav.ResolveErr)
		return
	}

	pages := make([]colaMenuPage, 0, 16)
	var walk func(group *odm_service.NavigationNode, nodes []*odm_service.NavigationNode)
	walk = func(group *odm_service.NavigationNode, nodes []*odm_service.NavigationNode) {
		for _, node := range nodes {
			if node.IsGroup {
				walk(node, node.Children)
				continue
			}
			if !node.HasPage() {
				continue
			}
			page := colaMenuPage{
				Code:         node.Code,
				Name:         node.Name,
				Path:         node.Path,
				ComponentKey: node.ComponentKey,
				SortOrder:    node.SortOrder,
			}
			if group != nil {
				page.GroupCode, page.GroupName = group.Code, group.Name
			}
			pages = append(pages, page)
		}
	}
	for _, group := range nav.Groups {
		walk(group, group.Children)
	}

	ctx.Resp.Header().Set("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, map[string]any{
		"groups":      nav.Groups,
		"pages":       pages,
		"home_path":   nav.HomePath,
		"active_code": nav.ActiveCode,
	})
}
