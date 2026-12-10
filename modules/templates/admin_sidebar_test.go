// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package templates

import (
	"bytes"
	"html/template"
	"os"
	"regexp"
	"strings"
	"testing"

	"gitea.dev/modules/translation"

	"github.com/stretchr/testify/require"
)

type adminSidebarGrants map[string]bool

func (g adminSidebarGrants) Can(code string) bool { return g[code] }

func TestAdminSidebarPreservesLinksAndVisibility(t *testing.T) {
	source, err := os.ReadFile("../../templates/admin/navbar.tmpl")
	require.NoError(t, err)
	funcs := newFuncMapWebPage()
	funcs["AppSubUrl"] = func() string { return "/cola" }
	funcs["ctx"] = func() any {
		return struct {
			RootData       map[string]any
			Locale         *translation.MockLocale
			CspScriptNonce string
		}{map[string]any{"ODMAdminSidebarCollapsed": false}, &translation.MockLocale{}, "sidebar-test"}
	}
	sidebar, err := template.New("sidebar").Funcs(funcs).Parse(string(source))
	require.NoError(t, err)
	urls := regexp.MustCompile(`href="/cola(/-/admin[^"]*)"`)
	render := func(t *testing.T, siteAdmin bool, grants adminSidebarGrants, active string) (string, []string) {
		t.Helper()
		var buf bytes.Buffer
		data := map[string]any{"IsAdmin": siteAdmin, "MenuNav": grants, active: active != ""}
		require.NoError(t, sidebar.Execute(&buf, data))
		var links []string
		for _, m := range urls.FindAllStringSubmatch(buf.String(), -1) {
			links = append(links, m[1])
		}
		return buf.String(), links
	}
	t.Run("site admin retains all routes, grouped in order", func(t *testing.T) {
		out, links := render(t, true, nil, "PageIsAdminODMBusinessEvents")
		require.Equal(t, []string{
			"/-/admin/users", "/-/admin/odm/org-shares", "/-/admin/odm/roles", "/-/admin/odm/menus", "/-/admin/odm/data-rights", "/-/admin/auths", "/-/admin/emails",
			"/-/admin/odm/business-objects", "/-/admin/odm/dictionaries",
			"/-/admin/odm/approvals", "/-/admin/config/automation-tasks", "/-/admin/odm/business-events",
			"/-/admin/config/ai", "/-/admin/monitor/ai_operations", "/-/admin/monitor/ai_logs", "/-/admin/odm/dingtalk",
			"/-/admin", "/-/admin/self_check", "/-/admin/config", "/-/admin/config/settings", "/-/admin/notices", "/-/admin/monitor/audit_logs", "/-/admin/monitor/stats", "/-/admin/monitor/cron", "/-/admin/monitor/queue", "/-/admin/monitor/stacktrace",
			"/-/admin/orgs", "/-/admin/badges", "/-/admin/odm/ui-kit",
		}, links)
		require.Equal(t, 6, strings.Count(out, "<summary "))
		require.Equal(t, 1, strings.Count(out, "<details open>"))
		require.Regexp(t, `href="/cola/-/admin/odm/business-events"[^>]*aria-current="page"`, out)
	})
	for _, tc := range []struct {
		name   string
		grants adminSidebarGrants
		links  []string
	}{
		{"organization users only", adminSidebarGrants{"admin_users": true}, []string{"/-/admin/users"}},
		{"organization sharing only", adminSidebarGrants{"admin_org_share": true}, []string{"/-/admin/odm/org-shares"}},
		{"both exceptions", adminSidebarGrants{"admin_users": true, "admin_org_share": true}, []string{"/-/admin/users", "/-/admin/odm/org-shares"}},
		{"no exception, even with a site-only grant", adminSidebarGrants{"admin_roles": true}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, links := render(t, false, tc.grants, "")
			require.Equal(t, tc.links, links)
			if len(tc.links) == 0 {
				require.Zero(t, strings.Count(out, "<summary "))
			} else {
				require.Equal(t, 1, strings.Count(out, "<summary "))
				require.Contains(t, out, "组织与权限")
			}
		})
	}
}
