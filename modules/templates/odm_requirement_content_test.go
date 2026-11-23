// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package templates

import (
	"bytes"
	"html/template"
	"os"
	"path/filepath"
	"testing"
	"time"

	odm_model "gitea.dev/models/odm"
	"github.com/stretchr/testify/require"
)

func TestODMRequirementContentTemplates(t *testing.T) {
	for _, page := range []string{"requirement_new", "requirement_detail"} {
		for _, edit := range []bool{false, true} {
			t.Run(page+map[bool]string{false: "/new", true: "/edit"}[edit], func(t *testing.T) {
				content, err := os.ReadFile(filepath.Join("..", "..", "templates", "odm", page+".tmpl"))
				require.NoError(t, err)
				tmpl, err := template.New("page").Funcs(newFuncMapWebPage()).Parse(string(content))
				require.NoError(t, err)
				editor, err := os.ReadFile(filepath.Join("..", "..", "templates", "odm", "requirement_editor.tmpl"))
				require.NoError(t, err)
				_, err = tmpl.New("odm/requirement_editor").Parse(string(editor))
				require.NoError(t, err)
				for _, name := range []string{"base/head", "base/footer", "base/alert"} {
					_, err = tmpl.New(name).Parse("")
					require.NoError(t, err)
				}
				data := map[string]any{
					"IsEdit":                       edit,
					"Requirement":                  &odm_model.ProjectRequirement{ID: 12, RequirementCode: "REQ-12", Title: "测试需求", Description: "<h2>需求正文</h2>", DescriptionFormat: "html", Status: "open", CreatedAt: time.Now(), UpdatedAt: time.Now()},
					"Form":                         &odm_model.ProjectRequirement{Description: "<h2>需求正文</h2>", DescriptionFormat: "html"},
					"Customer":                     &odm_model.Customer{CustomerName: "测试客户"},
					"CsrfTokenHtml":                template.HTML(`<input name="_csrf" value="proof">`),
					"RequirementEditorHTML":        template.HTML("<h2>需求正文</h2>"),
					"RequirementDescriptionHTML":   template.HTML("<h2>需求正文</h2>"),
					"RequirementAttachmentEnabled": true, "RequirementAttachmentMaxFiles": 5, "RequirementAttachmentMaxSize": 100,
					"RequirementAttachments": []*odm_model.RequirementAttachment{{ID: 7, Name: `资料<script>alert(1)</script>.txt`, Size: 1024, UploaderName: "上传人", CreatedAt: time.Now()}},
				}
				var out bytes.Buffer
				require.NoError(t, tmpl.ExecuteTemplate(&out, "page", data))
				rendered := out.String()
				require.Contains(t, rendered, "<h2>需求正文</h2>")
				require.NotContains(t, rendered, `资料<script>`)
				require.Contains(t, rendered, "/odm/requirements/12/attachments/7")
				require.Contains(t, rendered, "上传人")
				if page == "requirement_new" {
					require.Contains(t, rendered, `enctype="multipart/form-data"`)
					require.Contains(t, rendered, `name="attachments" multiple`)
					require.Contains(t, rendered, `name="remove_attachment_ids" value="7"`)
					require.Contains(t, rendered, `value="proof"`)
					if edit {
						require.Contains(t, rendered, `action="/odm/requirements/12/edit"`)
					} else {
						require.Contains(t, rendered, `action="/odm/requirements"`)
					}
				}
			})
		}
	}
}
