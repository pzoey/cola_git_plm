// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	stdcontext "context"
	"errors"
	"fmt"
	"net/http"
	"time"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const tplListImport templates.TplName = "odm/list_import"

// errListRowsWritten reports a loader that has already answered the request
// (e.g. with a server error page).
var errListRowsWritten = errors.New("list rows: response written")

// listLoader loads one page of a list with the filters of the request.
type listLoader func(ctx *context.Context, page, pageSize int) (rows []any, ids []int64, total int64, err error)

func customerRows(ctx *context.Context, page, pageSize int) ([]any, []int64, int64, error) {
	items, total, err := odm_service.ListCustomersForUser(ctx, ctx.Doer, odm_model.CustomerListOptions{
		Keyword: ctx.FormTrim("q"), Page: page, PageSize: pageSize, ListSpec: customerGrid(ctx).Spec(),
	})
	rows, ids := make([]any, 0, len(items)), make([]int64, 0, len(items))
	for _, item := range items {
		rows, ids = append(rows, item), append(ids, item.ID)
	}
	return rows, ids, total, err
}

func materialRows(ctx *context.Context, page, pageSize int) ([]any, []int64, int64, error) {
	items, total, err := odm_service.ListMaterialsForUser(ctx, ctx.Doer, odm_model.MaterialListOptions{
		Keyword: ctx.FormTrim("q"), Page: page, PageSize: pageSize, ListSpec: materialGrid(ctx).Spec(),
	})
	rows, ids := make([]any, 0, len(items)), make([]int64, 0, len(items))
	for _, item := range items {
		rows, ids = append(rows, item), append(ids, item.ID)
	}
	return rows, ids, total, err
}

func leadRows(ctx *context.Context, page, pageSize int) ([]any, []int64, int64, error) {
	items, total, err := odm_service.ListLeadsForUser(ctx, ctx.Doer, odm_model.LeadListOptions{
		Keyword: ctx.FormTrim("q"), Page: page, PageSize: pageSize, ListSpec: leadGrid(ctx).Spec(),
	})
	if err != nil {
		return nil, nil, 0, err
	}
	views := odm_service.DecorateLeads(ctx, ctx.Doer, items)
	rows, ids := make([]any, 0, len(views)), make([]int64, 0, len(views))
	for _, view := range views {
		rows, ids = append(rows, view), append(ids, view.ID)
	}
	return rows, ids, total, nil
}

// taskListScope reads the task list scope tab (kept beside the column
// filters) and the keyword.
func taskListScope(ctx *context.Context) (scope, keyword string) {
	scope = ctx.FormTrim("scope")
	if scope != "initiated" && scope != "all" {
		scope = "assigned"
	}
	return scope, ctx.FormTrim("q")
}

func taskRows(ctx *context.Context, page, pageSize int) ([]any, []int64, int64, error) {
	scope, keyword := taskListScope(ctx)
	userID := int64(0)
	if ctx.Doer != nil {
		userID = ctx.Doer.ID
	}
	items, total, err := odm_service.ListProjectTasksForUser(ctx, ctx.Doer, odm_service.ProjectTaskListOptions{
		UserID: userID, Scope: scope, Status: "all", Keyword: keyword, Page: page, PageSize: pageSize,
		ListSpec: taskGrid(ctx, scope).Spec(),
	})
	rows, ids := make([]any, 0, len(items)), make([]int64, 0, len(items))
	for _, item := range items {
		rows, ids = append(rows, item), append(ids, item.ID)
	}
	return rows, ids, total, err
}

func orderRows(ctx *context.Context, page, pageSize int) ([]any, []int64, int64, error) {
	items, total, err := odm_service.ListVisibleOrderItems(ctx, ctx.Doer, ctx.FormTrim("q"), "", orderGrid(ctx).Spec(), page, pageSize)
	rows, ids := make([]any, 0, len(items)), make([]int64, 0, len(items))
	for _, item := range items {
		rows, ids = append(rows, item), append(ids, item.ID)
	}
	return rows, ids, total, err
}

func projectRows(ctx *context.Context, page, pageSize int) ([]any, []int64, int64, error) {
	items, total, err := odm_service.ListVisibleProjectSummaries(ctx, ctx.Doer, ctx.FormTrim("q"), "", "", projectGrid(ctx).Spec(), page, pageSize)
	rows, ids := make([]any, 0, len(items)), make([]int64, 0, len(items))
	for _, item := range items {
		rows, ids = append(rows, item), append(ids, item.ID)
	}
	return rows, ids, total, err
}

func requirementRows(ctx *context.Context, page, pageSize int) ([]any, []int64, int64, error) {
	items, total, err := odm_service.ListProjectRequirementsForUser(ctx, ctx.Doer, odm_model.RequirementListOptions{
		Keyword: ctx.FormTrim("q"), Page: page, PageSize: pageSize, ListSpec: requirementGrid(ctx).Spec(),
	})
	if err != nil {
		return nil, nil, 0, err
	}
	list, ok := requirementListRows(ctx, items)
	if !ok {
		return nil, nil, 0, errListRowsWritten
	}
	rows, ids := make([]any, 0, len(list)), make([]int64, 0, len(list))
	for _, row := range list {
		rows, ids = append(rows, row), append(ids, row.ID)
	}
	return rows, ids, total, nil
}

func brandRows(ctx *context.Context, page, pageSize int) ([]any, []int64, int64, error) {
	items, total, err := odm_service.ListBrandsForUser(ctx, ctx.Doer, odm_model.BrandListOptions{
		Keyword: ctx.FormTrim("q"), CustomerID: ctx.FormInt64("customer_id"), Page: page, PageSize: pageSize, ListSpec: brandGrid(ctx).Spec(),
	})
	if err != nil {
		return nil, nil, 0, err
	}
	names, err := odm_service.BrandCustomerNames(ctx, items)
	if err != nil {
		return nil, nil, 0, err
	}
	rows, ids := make([]any, 0, len(items)), make([]int64, 0, len(items))
	for _, item := range items {
		rows, ids = append(rows, &brandListRow{Brand: item, CustomerName: names[item.CustomerID]}), append(ids, item.ID)
	}
	return rows, ids, total, nil
}

func supplierRows(ctx *context.Context, page, pageSize int) ([]any, []int64, int64, error) {
	items, total, err := odm_service.ListSuppliersForUser(ctx, ctx.Doer, odm_model.SupplierListOptions{
		Keyword: ctx.FormTrim("q"), Page: page, PageSize: pageSize, ListSpec: supplierGrid(ctx).Spec(),
	})
	rows, ids := make([]any, 0, len(items)), make([]int64, 0, len(items))
	for _, item := range items {
		rows, ids = append(rows, item), append(ids, item.ID)
	}
	return rows, ids, total, err
}

func categoryRows(ctx *context.Context, page, pageSize int) ([]any, []int64, int64, error) {
	items, total, err := odm_service.ListCategories(ctx, odm_model.CategoryListOptions{
		Keyword: ctx.FormTrim("q"), Page: page, PageSize: pageSize, ListSpec: categoryGrid(ctx).Spec(),
	})
	rows, ids := make([]any, 0, len(items)), make([]int64, 0, len(items))
	for _, item := range items {
		rows, ids = append(rows, item), append(ids, item.ID)
	}
	return rows, ids, total, err
}

func productRows(ctx *context.Context, page, pageSize int) ([]any, []int64, int64, error) {
	items, total, err := odm_service.ListProductsWithSpec(ctx, ctx.Doer, ctx.FormTrim("q"), productGrid(ctx).Spec(), page, pageSize)
	rows, ids := make([]any, 0, len(items)), make([]int64, 0, len(items))
	for _, item := range items {
		rows, ids = append(rows, item), append(ids, item.ID)
	}
	return rows, ids, total, err
}

// exportList answers 「导出所选」 (POST with ids: the ticked rows of the page
// the request names) and 「导出全部筛选结果」 (GET: every row of the filters,
// at most listExportMax). Only the columns the caller may see are written.
func exportList(ctx *context.Context, code, listPath, title string, load listLoader) {
	back := setting.AppSubURL + listPath
	query := ctx.Req.URL.Query()
	query.Del("page")
	if encoded := query.Encode(); encoded != "" {
		back += "?" + encoded
	}

	var rows []any
	if ctx.Req.Method == http.MethodPost {
		picked, err := listBatchIDs(ctx)
		if err != nil {
			ctx.Flash.Error(err.Error())
			ctx.RedirectToCurrentSite(ctx.FormString("redirect_to"), back)
			return
		}
		want := make(map[int64]bool, len(picked))
		for _, id := range picked {
			want[id] = true
		}
		page := ctx.FormInt("page")
		if page <= 0 {
			page = 1
		}
		all, ids, _, err := load(ctx, page, resolveListPageSize(ctx, code))
		if errors.Is(err, errListRowsWritten) {
			return
		}
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		for i, row := range all {
			if want[ids[i]] {
				rows = append(rows, row)
			}
		}
		if len(rows) == 0 {
			ctx.Flash.Error("勾选的记录已不在当前列表中，请刷新后重试")
			ctx.RedirectToCurrentSite(ctx.FormString("redirect_to"), back)
			return
		}
	} else {
		all, _, total, err := load(ctx, 1, listExportMax)
		if errors.Is(err, errListRowsWritten) {
			return
		}
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		if total > listExportMax {
			ctx.Flash.Error(fmt.Sprintf("筛选结果共 %d 条，超过单次导出上限 %d 条，请缩小搜索或筛选范围后再导出", total, listExportMax))
			ctx.Redirect(back)
			return
		}
		rows = all
	}

	cols := odm_service.ResolveListColumns(ctx, ctx.Doer, code, func(perm string) bool { return hasPerm(ctx, perm) }, listSchemaColumns(ctx, code)...)
	data, err := odm_service.BuildListWorkbook(title, cols.ExportColumns(), rows)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	serveWorkbook(ctx, fmt.Sprintf("%s-%s.xlsx", title, time.Now().Format("20060102-1504")), data)
}

func serveWorkbook(ctx *context.Context, filename string, data []byte) {
	size := int64(len(data))
	ctx.SetServeHeaders(context.ServeHeaderOptions{
		ContentType:   "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		ContentLength: &size,
		Filename:      filename,
	})
	// A list export carries business data: never keep it in a shared cache.
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")
	ctx.Resp.WriteHeader(http.StatusOK)
	_, _ = bytes.NewReader(data).WriteTo(ctx.Resp)
}

func CustomerExport(ctx *context.Context) {
	exportList(ctx, "customer", "/odm/customers", "客户", customerRows)
}

func MaterialExport(ctx *context.Context) {
	if !prepareMaterialListColumns(ctx) {
		return
	}
	exportList(ctx, "material", "/odm/materials", "物料", materialRows)
}

func LeadExport(ctx *context.Context) {
	exportList(ctx, "lead", "/odm/leads", "线索", leadRows)
}

func TaskExport(ctx *context.Context) {
	exportList(ctx, "task", "/odm/tasks", "工作任务", taskRows)
}

func OrderExport(ctx *context.Context) {
	exportList(ctx, "order", "/odm/orders", "订单", orderRows)
}

func ProjectExport(ctx *context.Context) {
	exportList(ctx, "project", "/odm/projects", "机会点", projectRows)
}

func RequirementExport(ctx *context.Context) {
	exportList(ctx, "requirement", "/odm/work-items", "工作事项", requirementRows)
}

func BrandExport(ctx *context.Context) {
	exportList(ctx, "brand", "/odm/brands", "品牌", brandRows)
}

func SupplierExport(ctx *context.Context) {
	exportList(ctx, "supplier", supplierListPath, "供应商", supplierRows)
}

func CategoryExport(ctx *context.Context) {
	exportList(ctx, "category", categoryListPath, "分类", categoryRows)
}

func ProductExport(ctx *context.Context) {
	exportList(ctx, "product", "/odm/products", "产品", productRows)
}

// ---- import ----

// listImport describes one import page.
type listImport struct {
	Title    string // 客户
	ListPath string // /odm/customers
	Fields   []odm_service.ImportField
	Notes    []string // extra import rules shown on the page
	Run      func(ctx *context.Context, file *bytes.Reader) (*odm_service.ImportResult, error)
}

func customerImport(ctx *context.Context) *listImport {
	return &listImport{Title: "客户", ListPath: "/odm/customers", Fields: odm_service.CustomerImportFields,
		Run: func(ctx *context.Context, file *bytes.Reader) (*odm_service.ImportResult, error) {
			return odm_service.ImportCustomers(ctx, ctx.Doer, file)
		}}
}

func supplierImport(ctx *context.Context) *listImport {
	return &listImport{Title: "供应商", ListPath: "/odm/suppliers", Fields: odm_service.SupplierImportFields,
		Run: func(ctx *context.Context, file *bytes.Reader) (*odm_service.ImportResult, error) {
			return odm_service.ImportSuppliers(ctx, ctx.Doer, file)
		}}
}

func materialImport(ctx *context.Context) *listImport {
	withPurchase := hasPerm(ctx, "odm:material:purchase-price")
	return &listImport{Title: "物料", ListPath: "/odm/materials", Fields: odm_service.MaterialImportFields(withPurchase),
		Notes: odm_service.MaterialImportNotes,
		Run: func(ctx *context.Context, file *bytes.Reader) (*odm_service.ImportResult, error) {
			return odm_service.ImportMaterials(ctx, ctx.Doer, file, withPurchase)
		}}
}

func renderListImport(ctx *context.Context, spec *listImport, result *odm_service.ImportResult) {
	ctx.Data["Title"] = "导入" + spec.Title
	ctx.Data["Import"] = spec
	ctx.Data["ImportListURL"] = setting.AppSubURL + spec.ListPath
	ctx.Data["ImportActionURL"] = setting.AppSubURL + spec.ListPath + "/import"
	ctx.Data["ImportTemplateURL"] = setting.AppSubURL + spec.ListPath + "/import/template"
	ctx.Data["ImportMaxRows"] = odm_service.ImportMaxRows
	ctx.Data["ImportResult"] = result
	ctx.HTML(http.StatusOK, tplListImport)
}

func showListImport(spec func(*context.Context) *listImport) func(*context.Context) {
	return func(ctx *context.Context) {
		renderListImport(ctx, spec(ctx), nil)
	}
}

func listImportTemplate(spec func(*context.Context) *listImport) func(*context.Context) {
	return func(ctx *context.Context) {
		s := spec(ctx)
		data, err := odm_service.ImportTemplateWorkbook(s.Title, s.Fields)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		serveWorkbook(ctx, s.Title+"导入模板.xlsx", data)
	}
}

// runListImport imports the valid rows of the uploaded file and renders the
// report of the rejected rows on the same page.
func runListImport(spec func(*context.Context) *listImport) func(*context.Context) {
	return func(ctx *context.Context) {
		s := spec(ctx)
		ctx.Req.Body = http.MaxBytesReader(ctx.Resp, ctx.Req.Body, odm_service.ImportMaxBytes+(1<<20))
		// AI uses the same authorized route and importer as a template upload.
		if err := ctx.Req.ParseForm(); err != nil {
			ctx.Flash.Error("导入请求无法读取", true)
			renderListImport(ctx, s, nil)
			return
		}
		if token := ctx.Req.PostForm.Get("ai_import_token"); token != "" {
			data, auditID, err := odm_service.ConfirmAIImport(ctx, ctx.Doer.ID, s.ListPath, token, s.Title, s.Fields)
			if err != nil {
				ctx.Flash.Error(err.Error(), true)
				renderListImport(ctx, s, nil)
				return
			}
			finishListImport(ctx, s, data, auditID)
			return
		}
		file, header, err := ctx.Req.FormFile("file")
		if err != nil {
			ctx.Flash.Error("请选择不超过 5 MB 的 .xlsx 文件", true)
			renderListImport(ctx, s, nil)
			return
		}
		defer file.Close()
		if header.Size > odm_service.ImportMaxBytes {
			ctx.Flash.Error("文件超过 5 MB，请拆分后再导入", true)
			renderListImport(ctx, s, nil)
			return
		}
		buf := new(bytes.Buffer)
		if _, err := buf.ReadFrom(file); err != nil {
			ctx.Flash.Error("读取文件失败，请重试", true)
			renderListImport(ctx, s, nil)
			return
		}
		finishListImport(ctx, s, buf.Bytes(), 0)
	}
}

func finishListImport(ctx *context.Context, s *listImport, data []byte, auditID int64) {
	result, err := s.Run(ctx, bytes.NewReader(data))
	if auditID > 0 {
		status, summary := "confirmed", ""
		if err != nil { status, summary = "failed", "导入服务未返回结果，请核对业务记录" }
		if result != nil { summary = fmt.Sprintf("导入 %d/%d 条，待审批 %d 条，未导入 %d 条", result.Created, result.Total, result.Pending, len(result.Errors)) }
		auditCtx, cancel := stdcontext.WithTimeout(stdcontext.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if auditErr := odm_model.FinishAIImportAudit(auditCtx, auditID, ctx.Doer.ID, status, summary); auditErr != nil {
			log.Warn("Could not finish AI import audit %d: %v", auditID, auditErr)
		}
	}
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		renderListImport(ctx, s, nil)
		return
	}
	renderListImport(ctx, s, result)
}

var (
	CustomerImportPage     = showListImport(customerImport)
	CustomerImportTemplate = listImportTemplate(customerImport)
	CustomerImportRun      = runListImport(customerImport)
	CustomerAIImportPreview = aiListImportPreview(customerImport)
	SupplierImportPage     = showListImport(supplierImport)
	SupplierImportTemplate = listImportTemplate(supplierImport)
	SupplierImportRun      = runListImport(supplierImport)
	SupplierAIImportPreview = aiListImportPreview(supplierImport)
	MaterialImportPage     = showListImport(materialImport)
	MaterialImportTemplate = listImportTemplate(materialImport)
	MaterialImportRun      = runListImport(materialImport)
	MaterialAIImportPreview = aiListImportPreview(materialImport)
)
