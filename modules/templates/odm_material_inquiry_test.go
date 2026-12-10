// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package templates

import (
	"bytes"
	"html/template"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/require"
)

var odmTemplateReference = regexp.MustCompile(`\{\{-?\s*(?:template|block)\s+"([^"]+)"`)

// loadODMTemplates parses the named templates together with every template
// they reference (recursively) from the templates directory. Names in stubs are
// defined empty instead, so layouts and request-bound components do not need a
// request context. Names without a file are partials defined inside another
// file.
func loadODMTemplates(t *testing.T, stubs []string, names ...string) *template.Template {
	t.Helper()
	funcs := newFuncMapWebPage()
	funcs["ctx"] = func() any { return nil }
	tmpl := template.New("root").Funcs(funcs)
	loaded := map[string]bool{}
	for _, stub := range stubs {
		_, err := tmpl.New(stub).Parse("")
		require.NoError(t, err)
		loaded[stub] = true
	}
	var load func(name string)
	load = func(name string) {
		if loaded[name] {
			return
		}
		loaded[name] = true
		content, err := os.ReadFile(filepath.Join("..", "..", "templates", filepath.FromSlash(name)+".tmpl"))
		if os.IsNotExist(err) {
			return
		}
		require.NoError(t, err, name)
		_, err = tmpl.New(name).Parse(string(content))
		require.NoError(t, err, name)
		for _, match := range odmTemplateReference.FindAllStringSubmatch(string(content), -1) {
			load(match[1])
		}
	}
	for _, name := range names {
		load(name)
	}
	return tmpl
}

// The material and product pages are rendered inside a request context
// (menus, permissions, layout components) that a unit test cannot provide, so
// every page is parsed with all the partials it pulls in, and the partials
// with their own data (inquiry history, work tasks, Schema extension fields)
// are rendered to check escaping.
func TestMaterialInquiryTemplates(t *testing.T) {
	pages := []string{"material_form", "material_list", "material_detail", "material_inquiry_form", "material_inquiry_detail", "product_detail", "workspace_history", "workspace_detail", "commit_workspace"}
	for _, page := range pages {
		t.Run(page, func(t *testing.T) {
			tmpl := loadODMTemplates(t, []string{"base/head", "base/footer", "base/alert", "base/paginate"}, "odm/"+page,
				"odm/material_inquiry_history", "odm/product_workspace_history", "odm/product_work_tasks", "odm/workspace_expectation",
				"odm/commit_workspace_files", "odm/commit_workspace_bom", "odm/schema/form_fields", "odm/schema/value")
			require.NotNil(t, tmpl.Lookup("odm/"+page))
		})
	}
}

func TestMaterialInquiryPartialsEscape(t *testing.T) {
	stubs := []string{"odm/components/list_pagination"}
	file := &odm_model.MaterialAttachment{ID: 7, Name: "附件 <script>.pdf", Kind: "image"}
	for _, populated := range []bool{false, true} {
		m := &odm_model.Material{ID: 1, MaterialCode: "M1", MaterialName: "物料 <script>", InquiryStatus: "pending", Status: "enabled"}
		inquiry := &odm_model.MaterialInquiry{ID: 6, MaterialID: 1, InquiryCode: "RFQ-1", Subject: "主题 <script>", Status: "processing", CreatedAt: time.Now()}
		data := map[string]any{"Material": m, "Inquiries": []*odm_model.MaterialInquiry{}, "InquiryHistoryHideNew": true, "QuantityUnitLabels": map[string]string{"pcs": "个"}}
		if populated {
			inquiry.Quotes = []*odm_model.MaterialInquirySupplier{
				{ID: 5, SupplierID: 4, Revision: 0, SupplierName: "供应商 <script>"},
				{ID: 8, SupplierID: 4, Revision: 1, SupplierName: "供应商 <script>", Price: "1.000001", Currency: "CNY", PriceUnit: "pcs", QuoteDate: "2026-12-01", Attachments: []*odm_model.MaterialAttachment{file}},
			}
			inquiry.EffectiveQuoteID = 8
			data["Inquiries"] = []*odm_model.MaterialInquiry{inquiry}
		}
		tmpl := loadODMTemplates(t, stubs, "odm/material_inquiry_history")
		var out bytes.Buffer
		require.NoError(t, tmpl.ExecuteTemplate(&out, "odm/material_inquiry_history", data))
		require.NotContains(t, out.String(), "<script>")
		if !populated {
			require.Contains(t, out.String(), "该物料暂无询价记录")
			continue
		}
		require.Contains(t, out.String(), "主题 &lt;script&gt;")
		require.Contains(t, out.String(), "供应商 &lt;script&gt;")
		require.Contains(t, out.String(), `href="/odm/material-files/7"`)
		require.Contains(t, out.String(), "1.000001 CNY / 个")
	}

	tmpl := loadODMTemplates(t, nil, "odm/product_work_tasks")
	var out bytes.Buffer
	require.NoError(t, tmpl.ExecuteTemplate(&out, "odm/product_work_tasks", map[string]any{
		"Tasks": []*odm_model.ProjectTask{{ID: 2, TaskTitle: "工作 <script>", TaskStatus: "pending", DueAt: time.Now()}},
	}))
	require.NotContains(t, out.String(), "<script>")
	require.Contains(t, out.String(), `href="/odm/tasks/2"`)
	require.Contains(t, out.String(), "待处理")
}

// The Schema extension partials replace the attribute library partial of the
// material and product forms: labels, options, values and links are escaped.
// The partials only read fields, so maps stand in for the service view models
// (the template package tests do not import services/odm).
func TestSchemaExtensionPartialsEscape(t *testing.T) {
	tmpl := loadODMTemplates(t, nil, "odm/schema/form_fields", "odm/schema/value")
	var out bytes.Buffer
	require.NoError(t, tmpl.ExecuteTemplate(&out, "odm/schema/form_fields", map[string]any{
		"Fields": []map[string]any{
			{"Key": "tags", "Name": "ext.1.tags", "ID": "odm-ext-tags", "Label": "多选 <script>", "Control": "multi_select",
				"Options": []map[string]any{{"Value": "a,b", "Label": "带逗号 <script>", "Selected": true}}},
			{"Key": "note", "Name": "ext.1.note", "ID": "odm-ext-note", "Label": "说明", "Control": "text", "Value": `"><script>`, "Required": true},
		},
	}))
	require.NotContains(t, out.String(), "<script>")
	require.Contains(t, out.String(), `value="a,b"`)
	require.Contains(t, out.String(), "checked")
	require.Contains(t, out.String(), `data-schema-key="note"`)

	out.Reset()
	require.NoError(t, tmpl.ExecuteTemplate(&out, "odm/schema/value", map[string]any{"Label": "链接", "Value": "官网 <script>", "Link": "https://example.com/a"}))
	require.NotContains(t, out.String(), "<script>")
	require.Contains(t, out.String(), `href="https://example.com/a"`)
}
