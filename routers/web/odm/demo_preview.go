package odm

import (
 "net/http"
 "gitea.dev/modules/templates"
 "gitea.dev/services/context"
)

// DemoPreview exposes isolated mock-data prototypes to site administrators only.
func DemoPreview(ctx *context.Context) {
 if ctx.Doer == nil || !ctx.Doer.IsAdmin {
  ctx.Error(http.StatusForbidden)
  return
 }
 page := ctx.Params("page")
 var tpl string
 switch page {
 case "", "dashboard":
  page = "dashboard"
  tpl = "odm/demo/dashboard"
 case "project":
  tpl = "odm/demo/project-workspace"
 case "product":
  tpl = "odm/demo/product-workspace"
 default:
  ctx.NotFound("ODM demo page", nil)
  return
 }
 ctx.Data["Title"] = "ColaGitPLM ODM Demo"
 ctx.Data["DemoPage"] = page
 ctx.HTML(http.StatusOK, templates.TplName(tpl))
}
