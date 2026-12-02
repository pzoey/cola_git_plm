// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"

	"gitea.dev/modules/httplib"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// ReqPerm returns a route middleware that refuses the request unless the
// signed-in account holds one button permission, for example
// odm:project:add. It is mounted after reqSignIn on the write routes and on the
// GET form pages of the same operation, like Gitea's RequireUnitWriter.
//
// The check only adds a gate in front of the handler: the page grant, the data
// permission and the business rules of the handler still apply. An identifier
// that is not registered panics while the routes are built, so a typo can not
// silently leave a route open or closed.
func ReqPerm(perms string) func(ctx *context.Context) {
	if !odm_service.IsRegisteredPerms(perms) {
		panic(fmt.Sprintf("ODM 按钮权限标识 %s 未在菜单资源中注册", perms))
	}
	return func(ctx *context.Context) {
		nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
		if nav == nil {
			nav = odm_service.BuildNavigation(ctx, ctx.Doer, ctx.Req.URL.Path)
		}
		if nav.HasPerm(perms) {
			return
		}
		if nav.ResolveErr != nil {
			ctx.ServerErrorAuto(nav.ResolveErr)
			return
		}
		renderPermNoAccess(ctx, perms)
	}
}

// renderPermNoAccess answers a refused operation. A browser gets the shared
// no-access page naming the operation; a script gets a plain error.
func renderPermNoAccess(ctx *context.Context, perms string) {
	name := odm_service.PermsName(perms)
	if !httplib.ClientAcceptHTML(ctx.Req) {
		ctx.JSON(http.StatusForbidden, map[string]any{
			"errorMessage": "无操作权限：" + name,
			"renderFormat": "text",
		})
		return
	}

	ctx.Data["Title"] = "无操作权限"
	ctx.Data["NoAccessPermsName"] = name
	ctx.HTML(http.StatusForbidden, tplMenuNoAccess)
}

// hasPerm reports whether the signed-in account holds one button permission in
// the current request. Handlers use it for a field level rule inside a form
// whose route is already guarded by another identifier.
func hasPerm(ctx *context.Context, perms string) bool {
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil {
		nav = odm_service.BuildNavigation(ctx, ctx.Doer, ctx.Req.URL.Path)
	}
	return nav.HasPerm(perms)
}
