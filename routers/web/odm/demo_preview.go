// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"
	"strings"

	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
)

// DemoPreview exposes isolated mock-data prototypes to site administrators only.
func DemoPreview(ctx *context.Context) {
	// Keep the preview restricted to administrators and avoid exposing its existence.
	if ctx.Doer == nil || !ctx.Doer.IsAdmin {
		ctx.NotFound()
		return
	}

	// The current Gitea context wrapper does not expose a generic Params method.
	// Resolve the optional page segment from the request path instead.
	basePath := setting.AppSubURL + "/odm/demo"
	page := strings.Trim(strings.TrimPrefix(ctx.Req.URL.Path, basePath), "/")

	var tpl string
	switch page {
	case "", "dashboard":
		page = "dashboard"
		tpl = "odm/demo/dashboard"
	case "products":
		tpl = "odm/demo/products"
	case "product-new":
		page = "create-product"
		tpl = "odm/demo/product-create"
	case "task-followup":
		page = "task-followup"
		tpl = "odm/demo/task-followup"
	case "change-preparation":
		page = "change-preparation"
		tpl = "odm/demo/change-preparation"
	case "project":
		tpl = "odm/demo/project-workspace"
	case "product":
		tpl = "odm/demo/product-workspace"
	default:
		ctx.NotFound()
		return
	}

	ctx.Data["Title"] = "ColaGitPLM ODM Demo"
	ctx.Data["DemoPage"] = page
	ctx.HTML(http.StatusOK, templates.TplName(tpl))
}
