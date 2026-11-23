// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package templates

import (
	"bytes"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"github.com/stretchr/testify/require"
)

type customerTemplatePerson struct {
	UserID    int64
	Name      string
	FullName  string
	Available bool
	Missing   bool
}

func TestODMCustomerTeamTemplate(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "templates", "odm", "customer_detail.tmpl"))
	require.NoError(t, err)
	tmpl, err := template.New("detail").Funcs(newFuncMapWebPage()).Parse(string(content))
	require.NoError(t, err)
	for _, name := range []string{"base/head", "base/footer", "base/alert"} {
		_, err = tmpl.New(name).Parse("")
		require.NoError(t, err)
	}
	for _, canManage := range []bool{false, true} {
		for _, historical := range []bool{false, true} {
			person := customerTemplatePerson{UserID: 9, Name: "person", FullName: "姓名 <script>alert(1)</script>", Available: true}
			if historical {
				person.Available, person.Missing = false, true
			}
			var out bytes.Buffer
			require.NoError(t, tmpl.ExecuteTemplate(&out, "detail", map[string]any{
				"Customer":              &odm_model.Customer{ID: 5, OwnerID: 9, CustomerCode: "C-5", CustomerName: "客户", Status: "enabled"},
				"CustomerTeam":          map[string]any{"Owner": &person, "Members": []customerTemplatePerson{person}},
				"CanManageCustomerTeam": canManage, "CustomerOwnerUnavailable": historical,
				"CustomerUsers":            []*user_model.User{{ID: 9, Name: "person", FullName: "姓名"}},
				"CustomerMemberCandidates": []*user_model.User{{ID: 10, Name: "candidate"}},
				"CsrfTokenHtml":            template.HTML(`<input name="_csrf" value="csrf-proof">`),
			}))
			html := out.String()
			require.Contains(t, html, "团队成员 1")
			require.NotContains(t, html, "<script>", "person names must be escaped")
			if canManage {
				require.Contains(t, html, `data-modal="#odm-customer-member-modal"`)
				require.Contains(t, html, `/odm/customers/5/team/members/9/remove`)
				require.Contains(t, html, `/odm/customers/5/owner`)
				require.Equal(t, 3, strings.Count(html, "csrf-proof"), "each write form needs CSRF protection")
			} else {
				require.NotContains(t, html, "<dialog")
				require.NotContains(t, html, `/team/members`)
				require.NotContains(t, html, "csrf-proof")
			}
			if historical {
				require.Contains(t, html, "原负责人账号已删除")
				require.Contains(t, html, "原成员账号已删除")
			}
		}
	}
	var empty bytes.Buffer
	require.NoError(t, tmpl.ExecuteTemplate(&empty, "detail", map[string]any{
		"Customer":              &odm_model.Customer{ID: 5, CustomerName: "客户", Status: "enabled"},
		"CustomerTeam":          map[string]any{"Owner": (*customerTemplatePerson)(nil), "Members": []customerTemplatePerson{}},
		"CanManageCustomerTeam": true,
	}))
	require.Contains(t, empty.String(), "暂未分配负责人")
	require.Contains(t, empty.String(), "暂无团队成员")
	require.Contains(t, empty.String(), "暂无可添加的有效人员")
	require.Contains(t, empty.String(), `type="submit" class="ui primary button" disabled`)
}

func TestODMCustomerOwnerFormSelection(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "templates", "admin", "odm", "customer_edit.tmpl"))
	require.NoError(t, err)
	tmpl, err := template.New("form").Funcs(newFuncMapWebPage()).Parse(string(content))
	require.NoError(t, err)
	for _, name := range []string{"admin/layout_head", "admin/layout_footer"} {
		_, err = tmpl.New(name).Parse("")
		require.NoError(t, err)
	}
	for _, id := range []int64{0, 9, 99999} {
		var out bytes.Buffer
		require.NoError(t, tmpl.ExecuteTemplate(&out, "form", map[string]any{
			"CustomerForm":             &odm_model.Customer{CustomerCode: "C", CustomerName: "客户", OwnerID: id, Status: "enabled"},
			"CustomerUsers":            []*user_model.User{{ID: 9, Name: "person", FullName: "姓名"}},
			"CustomerOwnerUnavailable": id == 99999,
		}))
		if id == 99999 {
			require.Contains(t, out.String(), `value="99999" selected`)
			require.Contains(t, out.String(), "原选择人员不可用")
		} else if id == 9 {
			require.Contains(t, out.String(), `value="9" selected`)
		} else {
			require.Contains(t, out.String(), `value="0" selected`)
		}
	}
}
