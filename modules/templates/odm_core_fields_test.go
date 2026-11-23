// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package templates

import (
	"html/template"
	"io"
	"os"
	"path/filepath"
	"testing"

	odm_model "gitea.dev/models/odm"
	"github.com/stretchr/testify/require"
)

func TestODMCoreFieldTemplates(t *testing.T) {
	root := filepath.Join("..", "..", "templates")
	for _, name := range []string{
		"odm/requirement_new", "odm/requirement_detail", "odm/project_new", "odm/project_detail",
		"odm/product_edit", "odm/product_detail", "odm/product_version_edit", "odm/product_wizard_attributes",
		"odm/task_new", "odm/task_edit", "odm/task_detail", "odm/task_form_fields",
		"admin/odm/customer_edit", "admin/odm/material_edit", "admin/odm/project_types",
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
}

// Render both identity branches: failed creates must not become /0/edit forms.
func TestODMCustomerFormIdentity(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "templates", "admin", "odm", "customer_edit.tmpl"))
	require.NoError(t, err)
	tmpl, err := template.New("form").Funcs(newFuncMapWebPage()).Parse(string(content))
	require.NoError(t, err)
	_, err = tmpl.New("admin/layout_head").Parse("")
	require.NoError(t, err)
	_, err = tmpl.New("admin/layout_footer").Parse("")
	require.NoError(t, err)
	for _, existing := range []*odm_model.Customer{nil, {ID: 5}} {
		require.NoError(t, tmpl.ExecuteTemplate(io.Discard, "form", map[string]any{
			"Customer": existing, "CustomerForm": &odm_model.Customer{CustomerCode: "C", CustomerName: "客户", Status: "enabled"}, "CsrfTokenHtml": template.HTML(""),
		}))
	}
}
