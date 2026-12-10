// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package templates

import (
	"bytes"
	"html/template"
	"os"
	"path/filepath"
	"testing"

	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/require"
)

// The templates moved from templates/admin/odm to templates/odm, and the
// attribute library partial odm/product_wizard_attributes was replaced by the
// shared Schema extension partials odm/schema/form_fields and odm/schema/value.
func TestODMCoreFieldTemplates(t *testing.T) {
	root := filepath.Join("..", "..", "templates")
	for _, name := range []string{
		"odm/requirement_new", "odm/requirement_detail", "odm/project_new", "odm/project_detail",
		"odm/product_edit", "odm/product_detail", "odm/product_version_edit", "odm/product_wizard",
		"odm/schema/form_fields", "odm/schema/value",
		"odm/task_new", "odm/task_edit", "odm/task_detail", "odm/task_form_fields",
		"odm/customer_form", "odm/material_form", "odm/project_types",
	} {
		t.Run(name, func(t *testing.T) {
			content, err := os.ReadFile(filepath.Join(root, name+".tmpl"))
			require.NoError(t, err)
			funcs := newFuncMapWebPage()
			funcs["ctx"] = func() any { return nil }
			_, err = template.New(name).Funcs(funcs).Parse(string(content))
			require.NoError(t, err)
		})
	}
	_, err := os.Stat(filepath.Join(root, "odm", "product_wizard_attributes.tmpl"))
	require.True(t, os.IsNotExist(err), "the attribute library partial was removed together with the attribute tables")
}

// Render both identity branches: failed creates must not become /0/edit forms.
// The contact name, phone and email inputs are gone (migration v450): contacts
// are maintained as customer contacts on the detail page.
func TestODMCustomerFormIdentity(t *testing.T) {
	tmpl := loadODMTemplates(t, []string{
		"base/head", "base/footer", "base/alert",
		"odm/components/page_header", "odm/components/form_style", "odm/components/form_alerts", "odm/components/person_picker_dialog",
	}, "odm/customer_form")
	for _, existing := range []*odm_model.Customer{nil, {ID: 5, CustomerName: "客户"}} {
		var out bytes.Buffer
		require.NoError(t, tmpl.ExecuteTemplate(&out, "odm/customer_form", map[string]any{
			"Customer": existing, "CustomerForm": &odm_model.Customer{CustomerCode: "C", CustomerName: "客户", Status: "enabled"},
			"CsrfTokenHtml": template.HTML(""), "ApprovalSubmitToken": "token", "CustomerDictionaryOptions": map[string][]any{},
			"CustomerOwnerName": "", "ErrorMsg": "",
		}))
		html := out.String()
		require.NotContains(t, html, `name="contact_`)
		require.Contains(t, html, "客户联系人")
		if existing == nil {
			require.Contains(t, html, `action="/odm/customers/new"`)
			require.Contains(t, html, `name="submit_token"`)
			continue
		}
		require.Contains(t, html, `action="/odm/customers/5/edit"`)
		require.NotContains(t, html, "/odm/customers/0/edit")
		require.NotContains(t, html, `name="submit_token"`)
		require.Contains(t, html, "readonly")
	}
}
