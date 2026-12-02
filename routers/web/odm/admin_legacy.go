// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"
	"strings"

	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
)

// legacyAdminODMPaths maps the old admin addresses of the business pages that
// moved to the front end onto their new paths. The rest of the old path and
// the query string are kept, so /-/admin/odm/customers/7/edit opens
// /odm/customers/7/edit. Only GET requests are redirected; the old admin
// write routes no longer exist.
var legacyAdminODMPaths = []struct {
	Old string
	New string
}{
	{"/customers", "/odm/customers"},
	{"/brands", "/odm/brands"},
	{"/materials", "/odm/materials"},
	{"/suppliers", "/odm/suppliers"},
	{"/categories", "/odm/material-categories"},
	{"/attributes", "/odm/attributes"},
	{"/requirement-types", "/odm/requirement-types"},
	{"/requirement-followup-types", "/odm/requirement-followup-types"},
	{"/task-types", "/odm/task-types"},
	{"/schemas", "/odm/schemas"},
	{"/process-templates", "/odm/process-templates"},
	{"/lead-stages", "/odm/lead-stages"},
	{"/project-types", "/odm/project-types"},
	{"/project-stages", "/odm/project-stages"},
	{"/approvals/flows", "/odm/approval-flows"},
}

// AdminLegacyRedirect answers an old /-/admin/odm address of a moved business
// page with a 302 to the front-end page. The new page applies its own menu and
// button permissions.
func AdminLegacyRedirect(ctx *context.Context) {
	rest := strings.TrimPrefix(ctx.Req.URL.Path, setting.AppSubURL)
	rest = strings.TrimPrefix(rest, "/-/admin/odm")
	target, matched := "", 0
	for _, item := range legacyAdminODMPaths {
		if (rest == item.Old || strings.HasPrefix(rest, item.Old+"/")) && len(item.Old) > matched {
			target, matched = item.New+rest[len(item.Old):], len(item.Old)
		}
	}
	if target == "" {
		ctx.NotFound()
		return
	}
	if ctx.Req.URL.RawQuery != "" {
		target += "?" + ctx.Req.URL.RawQuery
	}
	ctx.Redirect(setting.AppSubURL+target, http.StatusFound)
}
