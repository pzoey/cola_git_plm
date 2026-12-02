// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"html/template"
	"net/http"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplPrintTemplateList templates.TplName = "odm/print_template_list"
	tplPrintTemplateForm templates.TplName = "odm/print_template_form"
)

// printPageCSP allows the template's inline styles and same-site or inline
// images only: no script, no frame, no form and no external load.
const printPageCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"

func printTemplatesURL() string { return setting.AppSubURL + "/odm/print-templates" }

// PrintTemplateList lists the print templates of every print object.
func PrintTemplateList(ctx *context.Context) {
	items, err := odm_model.ListPrintTemplates(ctx, "")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	names := map[string]string{}
	for _, obj := range odm_service.ListPrintObjects() {
		names[obj.Code] = obj.Name
	}
	ctx.Data["Title"] = "打印模板"
	rows, pager := paginateList(ctx, "print_template", "page", items)
	ctx.Data["PrintTemplates"] = rows
	ctx.Data["ListPager"] = pager
	ctx.Data["PrintObjectNames"] = names
	ctx.HTML(http.StatusOK, tplPrintTemplateList)
}

func renderPrintTemplateForm(ctx *context.Context, item *odm_model.PrintTemplate, input odm_service.PrintTemplateInput) {
	ctx.Data["Title"] = "新建打印模板"
	if item != nil {
		ctx.Data["Title"] = "编辑打印模板"
		ctx.Data["PrintTemplate"] = item
	}
	if input.ObjectType == "" {
		input.ObjectType = odm_service.PrintObjectOrder
	}
	ctx.Data["Form"] = input
	ctx.Data["PrintObjects"] = odm_service.ListPrintObjects()
	ctx.Data["PrintObject"] = odm_service.GetPrintObject(input.ObjectType)
	ctx.HTML(http.StatusOK, tplPrintTemplateForm)
}

// PrintTemplateNew shows an empty editor.
func PrintTemplateNew(ctx *context.Context) {
	renderPrintTemplateForm(ctx, nil, odm_service.PrintTemplateInput{ObjectType: ctx.FormTrim("object_type")})
}

// PrintTemplateEdit shows the editor of one template.
func PrintTemplateEdit(ctx *context.Context) {
	item, err := odm_model.GetPrintTemplateByID(ctx, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	renderPrintTemplateForm(ctx, item, odm_service.PrintTemplateInput{
		ObjectType: item.ObjectType, Code: item.Code, Name: item.Name, Content: item.Content, IsDefault: item.IsDefault,
	})
}

// PrintTemplateSave creates or updates a template.
func PrintTemplateSave(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	var item *odm_model.PrintTemplate
	if id > 0 {
		var err error
		if item, err = odm_model.GetPrintTemplateByID(ctx, id); err != nil {
			ctx.NotFound()
			return
		}
	}
	input := odm_service.PrintTemplateInput{
		ObjectType: ctx.FormTrim("object_type"),
		Code:       ctx.FormTrim("code"),
		Name:       ctx.FormTrim("name"),
		Content:    ctx.FormString("content"),
		IsDefault:  ctx.FormBool("is_default"),
	}
	if item != nil {
		input.ObjectType = item.ObjectType
	}
	saved, err := odm_service.SavePrintTemplate(ctx, ctx.Doer, id, input)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		renderPrintTemplateForm(ctx, item, input)
		return
	}
	ctx.Flash.Success("打印模板已保存")
	ctx.Redirect(printTemplatesURL() + "/" + strconv.FormatInt(saved.ID, 10) + "/edit")
}

// PrintTemplateStatus enables or disables a template.
func PrintTemplateStatus(ctx *context.Context) {
	if err := odm_service.SetPrintTemplateStatus(ctx, ctx.Doer, ctx.PathParamInt64("id"), ctx.FormTrim("status")); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("打印模板状态已更新")
	}
	ctx.Redirect(printTemplatesURL())
}

// PrintTemplateDelete deletes a template.
func PrintTemplateDelete(ctx *context.Context) {
	if err := odm_service.DeletePrintTemplate(ctx, ctx.PathParamInt64("id")); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("打印模板已删除")
	}
	ctx.Redirect(printTemplatesURL())
}

// PrintTemplatePreview renders a saved template with the object's sample
// data. The editor shows it in a sandboxed frame.
func PrintTemplatePreview(ctx *context.Context) {
	item, err := odm_model.GetPrintTemplateByID(ctx, ctx.PathParamInt64("id"))
	if err != nil {
		ctx.NotFound()
		return
	}
	obj := odm_service.GetPrintObject(item.ObjectType)
	if obj == nil {
		ctx.NotFound()
		return
	}
	body, err := odm_service.RenderPrintTemplate(item.Content, obj.Sample())
	if err != nil {
		body = template.HTML("<p>模板无法预览：" + template.HTMLEscapeString(err.Error()) + "</p>") //nolint:gosec // escaped
	}
	writePrintPage(ctx, item.Name+"（示例数据）", body, nil, "")
}

// PrintDocument prints one business object with an enabled template. The
// route checks the print button; the loader checks the data permission.
func PrintDocument(objectCode string) func(ctx *context.Context) {
	return func(ctx *context.Context) {
		var doc any
		var title, printPath string
		switch objectCode {
		case odm_service.PrintObjectOrder:
			projectID, orderID := ctx.PathParamInt64("id"), ctx.PathParamInt64("order_id")
			if !requireProjectMembership(ctx, projectID) {
				return
			}
			order, err := odm_model.GetProjectOrderByID(ctx, orderID)
			if err != nil || order.ProjectID != projectID {
				ctx.NotFound()
				return
			}
			d, err := odm_service.BuildOrderPrintDoc(ctx, ctx.Doer, projectID, orderID)
			if err != nil {
				ctx.NotFound()
				return
			}
			doc, title = d, d.Order.Code
			printPath = "/odm/projects/" + strconv.FormatInt(projectID, 10) + "/orders/" + strconv.FormatInt(orderID, 10) + "/print"
		default:
			ctx.NotFound()
			return
		}
		tpl, all, err := odm_service.PickPrintTemplate(ctx, objectCode, ctx.FormInt64("template"))
		if err != nil {
			ctx.Flash.Error(err.Error())
			ctx.RedirectToCurrentSite(ctx.FormString("redirect_to"), setting.AppSubURL+"/")
			return
		}
		body, err := odm_service.RenderPrintTemplate(tpl.Content, doc)
		if err != nil {
			body = template.HTML("<p>打印模板有误，请联系管理员。</p>")
		}
		writePrintPage(ctx, tpl.Name+" "+title, body, all, printPath)
	}
}

// writePrintPage writes a standalone A4 page outside the site layout, so no
// site script runs on it. A bar (hidden when printing) switches templates.
func writePrintPage(ctx *context.Context, title string, body template.HTML, choices []*odm_model.PrintTemplate, basePath string) {
	var sb strings.Builder
	sb.WriteString(`<!DOCTYPE html><html lang="zh-CN"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>`)
	sb.WriteString(template.HTMLEscapeString(title))
	sb.WriteString(`</title><style>
@page{size:A4;margin:12mm}
html,body{margin:0;background:#fff;color:#222;font-family:-apple-system,"PingFang SC","Microsoft YaHei",sans-serif}
.odm-print-sheet{box-sizing:border-box;max-width:210mm;margin:0 auto;padding:12mm}
.odm-print-bar{box-sizing:border-box;max-width:210mm;margin:0 auto;padding:8px 12mm;font-size:12px;color:#555;border-bottom:1px solid #ddd}
.odm-print-bar a{margin-right:10px}
@media print{.odm-print-bar{display:none}.odm-print-sheet{padding:0;max-width:none}}
</style></head><body>`)
	if basePath != "" {
		sb.WriteString(`<div class="odm-print-bar">使用浏览器的打印功能（Ctrl+P / ⌘P）打印，或在打印对话框中选择「另存为 PDF」。`)
		if len(choices) > 1 {
			sb.WriteString(`　模板：`)
			for _, c := range choices {
				sb.WriteString(`<a href="` + template.HTMLEscapeString(setting.AppSubURL+basePath) + `?template=` + strconv.FormatInt(c.ID, 10) + `">` + template.HTMLEscapeString(c.Name) + `</a>`)
			}
		}
		sb.WriteString(`</div>`)
	}
	sb.WriteString(`<div class="odm-print-sheet">`)
	sb.WriteString(string(body))
	sb.WriteString(`</div></body></html>`)

	header := ctx.Resp.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Content-Security-Policy", printPageCSP)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("Cache-Control", "private, no-store")
	ctx.Resp.WriteHeader(http.StatusOK)
	_, _ = ctx.Resp.Write([]byte(sb.String()))
}
