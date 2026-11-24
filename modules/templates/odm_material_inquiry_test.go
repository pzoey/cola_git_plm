package templates

import (
	"bytes"
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	odm_model "gitea.dev/models/odm"

	"github.com/stretchr/testify/require"
)

func TestMaterialInquiryTemplates(t *testing.T) {
	pages := []string{"material_form", "material_list", "material_detail", "material_inquiry_form", "material_inquiry_detail", "product_detail", "workspace_history", "workspace_detail", "commit_workspace"}
	for _, page := range pages {
		t.Run(page, func(t *testing.T) {
			tmpl := template.New("page").Funcs(newFuncMapWebPage())
			names := append([]string{page}, "material_inquiry_history", "product_workspace_history", "product_work_tasks", "workspace_expectation", "product_wizard_attributes", "commit_workspace_files", "commit_workspace_bom")
			for i, name := range names {
				b, err := os.ReadFile(filepath.Join("../../templates/odm", name+".tmpl"))
				require.NoError(t, err)
				key := "odm/" + name
				if i == 0 {
					key = "page"
				}
				child := tmpl
				if i > 0 {
					child = tmpl.New(key)
				}
				_, err = child.Funcs(newFuncMapWebPage()).Parse(string(b))
				require.NoError(t, err)
			}
			for _, name := range []string{"base/head", "base/footer", "base/alert", "base/paginate"} {
				_, err := tmpl.New(name).Parse("")
				require.NoError(t, err)
			}
			for _, populated := range []bool{false, true} {
				m := &odm_model.Material{ID: 1, MaterialCode: "M1", MaterialName: "物料 <script>", InquiryStatus: "pending", Status: "enabled"}
				w := &odm_model.CommitWorkspace{ID: 9, ProductID: 2, ProductVersionID: 3, Status: "open", WorkspaceUUID: "uuid", CreatedAt: time.Now()}
				v := map[string]any{"ID": int64(3), "VersionCode": "V1"}
				inquiry := &odm_model.MaterialInquiry{ID: 6, MaterialID: 1, Subject: "主题 <script>", Status: "processing", CreatedAt: time.Now()}
				file := &odm_model.MaterialAttachment{ID: 7, Name: "附件 <script>.pdf", Kind: "image"}
				change := map[string]any{"Workspace": w, "Code": "EC-9", "StatusLabel": "暂存", "CreatedAt": time.Now()}
				data := map[string]any{"Material": m, "Product": &odm_model.Product{ID: 2, ProductName: "产品"}, "Workspace": w, "CurrentVersion": v, "CurrentVersionID": int64(3), "ProductID": int64(2), "Inquiry": inquiry, "Change": change, "FormAction": "/odm/materials/new", "CsrfTokenHtml": template.HTML(`<input name="_csrf" value="proof">`), "SelectedCategoryID": int64(0), "ActiveTab": "files", "WorkspaceTab": "files", "CanWriteCode": true, "CanWriteVersion": true, "CanEditWorkspace": true, "Page": map[string]any{"Paginator": map[string]any{"TotalPages": 1}}, "MaterialAttributeFields": []any{}}
				if populated {
					inquiry.Quotes = []*odm_model.MaterialInquirySupplier{{ID: 5, SupplierID: 4, Revision: 0, SupplierName: "供应商"}, {ID: 8, SupplierID: 4, Revision: 1, SupplierName: "供应商", Price: "1.000001", Attachments: []*odm_model.MaterialAttachment{file}}}
					data["Inquiries"] = []*odm_model.MaterialInquiry{inquiry}
					data["MaterialFiles"] = []*odm_model.MaterialAttachment{file}
					data["Materials"] = []*odm_model.Material{m}
					data["WorkspaceHistory"] = []map[string]any{change}
					data["MaterialDrafts"] = []map[string]any{{"UUID": "draft", "Input": map[string]any{"MaterialCode": "D1", "MaterialName": "草稿"}, "Files": []*odm_model.MaterialAttachment{file}}}
					data["InquiryMaterials"] = []map[string]any{{"Material": m, "Ongoing": true}}
					data["BranchTasks"] = []*odm_model.ProjectTask{{ID: 2, TaskTitle: "工作", TaskStatus: "pending", DueAt: time.Now()}}
				}
				var out bytes.Buffer
				require.NoError(t, tmpl.ExecuteTemplate(&out, "page", data))
				require.NotContains(t, out.String(), "<script>")
				require.Contains(t, out.String(), "odm-engineering-page")
				if page == "product_detail" {
					require.Contains(t, out.String(), `href="/odm/products/2?tab=tasks&amp;version_id=3"`)
					require.Equal(t, 1, strings.Count(out.String(), `aria-label="当前产品工作任务"`))
					data["ActiveTab"] = "tasks"
					out.Reset()
					require.NoError(t, tmpl.ExecuteTemplate(&out, "page", data))
					require.Contains(t, out.String(), `class="active item" href="/odm/products/2?tab=tasks&amp;version_id=3"`)
					require.Equal(t, 1, strings.Count(out.String(), `aria-label="当前产品工作任务"`))
					require.Contains(t, out.String(), `href="/odm/tasks?scope=assigned"`)
				}

				if page == "material_form" {
					require.Contains(t, out.String(), `name="workspace_uuid"`)
					require.Contains(t, out.String(), `value="proof"`)
				}
			}
		})
	}
}
