// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// listGrid parses the column header filters and the sort of a standalone
// list (odm_service.BuildListGrid). The list page, its export and its paging
// all call it with the same request, so they always show the same rows.
// defaults are column filters applied while the URL does not name the column,
// e.g. the customer library shows enabled customers until the status column
// is filtered.
func listGrid(ctx *context.Context, code, path string, defaults map[string][]string) *odm_service.ListGrid {
	return odm_service.BuildListGrid(ctx, odm_service.ListGridOptions{
		Code:     code,
		Action:   setting.AppSubURL + path,
		Query:    ctx.Req.URL.Query(),
		Columns:  odm_service.AllowedListColumns(code, func(perm string) bool { return hasPerm(ctx, perm) }, listSchemaColumns(ctx, code)...),
		Defaults: defaults,
		Loc:      setting.DefaultUILocation,
	})
}

// listToolbarSpec declares the toolbar of one standalone list page.
type listToolbarSpec struct {
	Code        string
	Path        string // list path without AppSubURL, e.g. /odm/customers
	Noun        string // 客户
	Placeholder string
	// NewPath / EditPath default to Path+"/new" and Path+"/{id}/edit"; "-"
	// means the list has no such page.
	NewPath, EditPath string
	ImportPath        string // "" = no import
}

// listToolbar is published as ListToolbar for odm/components/list_toolbar.
// Every button is already filtered by its button permission; refresh and the
// column settings are not permissions.
type listToolbar struct {
	Noun         string
	Placeholder  string
	NewURL       string
	EditURL      string // with __odm_edit_id__
	ImportURL    string
	SearchSelect *listToolbarSelect
	ModalActions []listToolbarModal
}

type listToolbarSelect struct {
	Name     string
	Label    string
	AllLabel string
	Value    string
	Options  []odm_service.SchemaOption
}

type listToolbarModal struct {
	Target string
	Label  string
	Icon   string
}

// publishListToolbar publishes the toolbar and the header grid of a list
// page. batch is the result of publishListTools / publishListBatch; the edit
// button needs the row checkboxes, so it turns the batch form on.
func publishListToolbar(ctx *context.Context, spec listToolbarSpec, grid *odm_service.ListGrid, batch *listBatch) {
	ctx.Data["ListGrid"] = grid
	tb := &listToolbar{Noun: spec.Noun, Placeholder: spec.Placeholder}
	if spec.NewPath != "-" && permAllowed(ctx, "odm:"+spec.Code+":add") {
		p := spec.NewPath
		if p == "" {
			p = spec.Path + "/new"
		}
		tb.NewURL = setting.AppSubURL + p
	}
	if spec.EditPath != "-" && permAllowed(ctx, "odm:"+spec.Code+":edit") {
		p := spec.EditPath
		if p == "" {
			p = spec.Path + "/{id}/edit"
		}
		// html/template URL-escapes braces in data-odm-edit-url. Use a
		// path-safe token until the browser inserts the selected record ID.
		tb.EditURL = setting.AppSubURL + strings.Replace(p, "{id}", "__odm_edit_id__", 1)
	}
	if spec.ImportPath != "" && permAllowed(ctx, "odm:"+spec.Code+":import") {
		tb.ImportURL = setting.AppSubURL + spec.ImportPath
	}
	ctx.Data["ListToolbar"] = tb
	if batch != nil && tb.EditURL != "" {
		batch.Edit = true
		ctx.Data["ListBatch"] = batch
	}
}

func permAllowed(ctx *context.Context, perm string) bool {
	return odm_service.IsRegisteredPerms(perm) && hasPerm(ctx, perm)
}

// isListGridParam reports whether a query key is a column filter of the
// list grid; the return cookie keeps them with the other list parameters.
func isListGridParam(key string) bool {
	for _, prefix := range []string{odm_service.ListFilterParam, odm_service.ListMinParam, odm_service.ListMaxParam} {
		if rest, ok := strings.CutPrefix(key, prefix); ok {
			if rest == "" || len(rest) > 40 {
				return false
			}
			for _, r := range rest {
				if !(r == '_' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
					return false
				}
			}
			return true
		}
	}
	return false
}

// ---- grids and toolbars of the standalone lists ----

var enabledOnly = map[string][]string{"status": {"enabled"}}

func customerGrid(ctx *context.Context) *odm_service.ListGrid {
	return listGrid(ctx, "customer", "/odm/customers", enabledOnly)
}

func materialGrid(ctx *context.Context) *odm_service.ListGrid {
	return listGrid(ctx, "material", "/odm/materials", enabledOnly)
}

func leadGrid(ctx *context.Context) *odm_service.ListGrid {
	return listGrid(ctx, "lead", "/odm/leads", nil)
}

// taskGrid keeps the former default of 「我处理的」「我发起的」: open tasks
// (pending and in progress) until the status column is filtered.
func taskGrid(ctx *context.Context, scope string) *odm_service.ListGrid {
	var defaults map[string][]string
	if scope != "all" {
		defaults = map[string][]string{"status": {odm_model.ProjectTaskStatusPending, odm_model.ProjectTaskStatusInProgress}}
	}
	return listGrid(ctx, "task", "/odm/tasks", defaults)
}

func orderGrid(ctx *context.Context) *odm_service.ListGrid {
	return listGrid(ctx, "order", "/odm/orders", nil)
}

var (
	customerToolbar = listToolbarSpec{Code: "customer", Path: "/odm/customers", Noun: "客户",
		Placeholder: "搜索客户名称、编码、国家或联系人", ImportPath: "/odm/customers/import"}
	materialToolbar = listToolbarSpec{Code: "material", Path: "/odm/materials", Noun: "物料",
		Placeholder: "搜索物料编码、名称或规格", ImportPath: "/odm/materials/import"}
	leadToolbar = listToolbarSpec{Code: "lead", Path: "/odm/leads", Noun: "线索", Placeholder: "搜索线索编号、名称或销售预期"}
	taskToolbar = listToolbarSpec{Code: "task", Path: "/odm/tasks", Noun: "任务", Placeholder: "搜索任务标题或编号"}
	// Orders are created and edited inside their opportunity.
	orderToolbar = listToolbarSpec{Code: "order", Path: "/odm/orders", Noun: "订单", Placeholder: "搜索订单编号、名称、客户或客户 PO",
		NewPath: "-", EditPath: "-"}
)

func projectGrid(ctx *context.Context) *odm_service.ListGrid {
	return listGrid(ctx, "project", "/odm/projects", nil)
}

func requirementGrid(ctx *context.Context) *odm_service.ListGrid {
	return listGrid(ctx, "requirement", "/odm/work-items", nil)
}

func brandGrid(ctx *context.Context) *odm_service.ListGrid {
	return listGrid(ctx, "brand", "/odm/brands", nil)
}

func supplierGrid(ctx *context.Context) *odm_service.ListGrid {
	return listGrid(ctx, "supplier", supplierListPath, nil)
}

func categoryGrid(ctx *context.Context) *odm_service.ListGrid {
	return listGrid(ctx, "category", categoryListPath, nil)
}

func productGrid(ctx *context.Context) *odm_service.ListGrid {
	return listGrid(ctx, "product", "/odm/products", nil)
}

var (
	projectToolbar     = listToolbarSpec{Code: "project", Path: "/odm/projects", Noun: "机会点", Placeholder: "搜索机会点编号、名称或客户"}
	requirementToolbar = listToolbarSpec{Code: "requirement", Path: "/odm/work-items", Noun: "工作事项", Placeholder: "搜索工作事项编号、标题或描述"}
	brandToolbar       = listToolbarSpec{Code: "brand", Path: "/odm/brands", Noun: "品牌", Placeholder: "搜索品牌名称或说明"}
	supplierToolbar    = listToolbarSpec{Code: "supplier", Path: supplierListPath, Noun: "供应商", Placeholder: "搜索供应商名称或编码",
		ImportPath: supplierListPath + "/import"}
	categoryToolbar = listToolbarSpec{Code: "category", Path: categoryListPath, Noun: "分类", Placeholder: "搜索分类名称或编码"}
	productToolbar  = listToolbarSpec{Code: "product", Path: "/odm/products", Noun: "产品", Placeholder: "搜索产品名称或编码"}
)
