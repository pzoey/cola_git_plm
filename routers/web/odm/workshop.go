// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"

	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/routers/common"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// 「美源车间」（T22）是钉钉工作台里的封闭移动入口。本文件只做入口隔离：
// 独立布局、独立登录入口、独立的拒绝页和 404，页面中不出现任何 PLM 链接。
// 包装采集功能尚未开发。
//
// 这些页面不挂 reqSignIn：未登录时不能落到 PLM 登录页，停用账号也不能落到
// PLM 的提示页，所以账号检查由 productionAssistantSignedIn 自己完成。

const (
	tplProductionAssistantHome    templates.TplName = "odm/workshop/home"
	tplProductionAssistantMessage templates.TplName = "odm/workshop/message"
)

// IsProductionAssistantPath reports whether a request path belongs to the
// 「美源车间」pages.
func IsProductionAssistantPath(requestPath string) bool {
	return odm_service.IsProductionAssistantPath(requestPath)
}

// ProductionAssistantLoginURL is the DingTalk sign-in entry of「美源车间」.
func ProductionAssistantLoginURL() string {
	return setting.AppSubURL + odm_service.ProductionAssistantPath + "/login"
}

// RenderProductionAssistantMessage renders the closed mobile message page.
// retry adds the only action of the page: entering「美源车间」again.
func RenderProductionAssistantMessage(ctx *context.Context, status int, title, message string, retry bool) {
	ctx.Data["Title"] = title
	ctx.Data["WorkshopMessage"] = message
	ctx.Data["WorkshopRetryURL"] = ""
	if retry {
		ctx.Data["WorkshopRetryURL"] = ProductionAssistantLoginURL()
	}
	ctx.HTML(status, tplProductionAssistantMessage)
}

// productionAssistantSignedIn checks the account and the「美源车间」grant. It
// answers the request itself and returns false when the page may not open.
func productionAssistantSignedIn(ctx *context.Context) bool {
	if !ctx.IsSigned || ctx.Doer == nil {
		ctx.Redirect(ProductionAssistantLoginURL())
		return false
	}
	check := common.CheckSignedInUser(ctx.Doer, ctx.Session)
	if check.NeedActivateAccount || check.LoginIsProhibited {
		RenderProductionAssistantMessage(ctx, http.StatusForbidden, "账号不可用", "当前账号已停用或未激活，请联系管理员。", false)
		return false
	}
	// A first sign-in password change is not required here: the person entered
	// through DingTalk and does not use the password on this page.

	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil {
		nav = odm_service.BuildNavigation(ctx, ctx.Doer, ctx.Req.URL.Path)
	}
	if nav.SignedOut || !nav.Can(odm_service.MenuCodeProductionAssistant) {
		RenderProductionAssistantMessage(ctx, http.StatusForbidden, "无访问权限", "当前账号未开通「美源车间」，请联系管理员在角色管理中授权。", false)
		return false
	}
	return true
}

// ProductionAssistantHome renders the「美源车间」home page.
func ProductionAssistantHome(ctx *context.Context) {
	if !productionAssistantSignedIn(ctx) {
		return
	}
	ctx.Data["Title"] = "美源车间"
	ctx.HTML(http.StatusOK, tplProductionAssistantHome)
}

// ProductionAssistantNotFound answers an unknown「美源车间」path inside the
// closed layout instead of the PLM 404 page.
func ProductionAssistantNotFound(ctx *context.Context) {
	RenderProductionAssistantMessage(ctx, http.StatusNotFound, "页面不存在", "该页面不存在，请返回美源车间首页。", true)
}
