// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"net/http"

	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/routers/common"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// 「美源车间」（T22）是钉钉工作台里的封闭移动入口。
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

// productionAssistantAccess is shared by the mobile page and its JSON API.
func productionAssistantAccess(ctx *context.Context) (int, string) {
	ctx.Resp.Header().Set("Cache-Control", "private, no-store")
	if !ctx.IsSigned || ctx.Doer == nil {
		return http.StatusUnauthorized, "请重新登录美源车间。"
	}
	check := common.CheckSignedInUser(ctx.Doer, ctx.Session)
	if check.NeedActivateAccount || check.LoginIsProhibited {
		return http.StatusForbidden, "当前账号已停用或未激活，请联系管理员。"
	}
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil {
		nav = odm_service.BuildNavigation(ctx, ctx.Doer, ctx.Req.URL.Path)
	}
	if nav.SignedOut || !nav.Can(odm_service.MenuCodeProductionAssistant) {
		return http.StatusForbidden, "当前账号未开通「美源车间」，请联系管理员在角色管理中授权。"
	}
	return http.StatusOK, ""
}

// ProductionAssistantHome renders the task list or the selected task’s operations.
func ProductionAssistantHome(ctx *context.Context) {
	status, message := productionAssistantAccess(ctx)
	switch status {
	case http.StatusUnauthorized:
		ctx.Redirect(ProductionAssistantLoginURL())
		return
	case http.StatusForbidden:
		RenderProductionAssistantMessage(ctx, status, "无法访问", message, false)
		return
	}
	ctx.Data["Title"] = "美源车间"
	ctx.Data["WorkshopHome"] = setting.AppSubURL + odm_service.ProductionAssistantPath
	ctx.Data["WorkshopAPI"] = setting.AppSubURL + odm_service.ProductionAssistantPath + "/api"
	ctx.Data["WorkshopLogin"] = ProductionAssistantLoginURL()
	if ctx.FormString("task_id") != "" {
		task, err := odm_service.PackingTaskDetail(ctx, ctx.FormInt64("task_id"))
		var problem *odm_service.PackingError
		switch {
		case errors.As(err, &problem):
			ctx.Redirect(setting.AppSubURL + odm_service.ProductionAssistantPath)
			return
		case err != nil:
			log.Error("Load workshop packing task: %v", err)
			RenderProductionAssistantMessage(ctx, http.StatusInternalServerError, "加载失败", "暂时无法加载装箱任务。", true)
			return
		}
		ctx.Data["PackingTask"] = task
		summary, err := odm_service.GetPackingTaskSummary(ctx, task)
		if err != nil {
			log.Error("Load workshop packing task summary: %v", err)
		} else {
			ctx.Data["PackingTaskSummary"] = summary
		}
	} else {
		tasks, err := odm_service.PackingTasks(ctx)
		if err != nil {
			log.Error("Load workshop packing tasks: %v", err)
			RenderProductionAssistantMessage(ctx, http.StatusInternalServerError, "加载失败", "暂时无法加载装箱任务。", true)
			return
		}
		ctx.Data["PackingTasks"] = tasks
	}
	ctx.HTML(http.StatusOK, tplProductionAssistantHome)
}

func workshopAPIAllowed(ctx *context.Context) bool {
	status, message := productionAssistantAccess(ctx)
	if status != http.StatusOK {
		ctx.JSON(status, map[string]string{"error": message})
		return false
	}
	return true
}

func workshopAPIError(ctx *context.Context, err error) {
	status := http.StatusInternalServerError
	message := "操作未确认，请查询当前装箱状态后重试。"
	var problem *odm_service.PackingError
	if errors.As(err, &problem) {
		status = http.StatusBadRequest
		if problem.NotFound {
			status = http.StatusNotFound
		}
		message = problem.Message
	} else {
		log.Error("Workshop packing: %v", err)
	}
	ctx.JSON(status, map[string]string{"error": message})
}

var workshopCrossOrigin = http.NewCrossOriginProtection()

func ProductionAssistantScan(ctx *context.Context) {
	if err := workshopCrossOrigin.Check(ctx.Req); err != nil {
		ctx.JSON(http.StatusForbidden, map[string]string{"error": "请从美源车间页面发起扫码。"})
		return
	}
	if !workshopAPIAllowed(ctx) {
		return
	}
	taskID := ctx.FormInt64("task_id")
	if taskID <= 0 {
		ctx.JSON(http.StatusBadRequest, map[string]string{"error": "请先选择装箱任务"})
		return
	}
	action, code := ctx.FormString("action"), ctx.FormString("code")
	mode, id := "lookup", ctx.FormInt64("unit_id")
	var err error
	switch action {
	case "open":
		mode = "load"
		unit, openErr := odm_service.OpenPackingContainer(ctx, ctx.FormString("kind"), code, taskID)
		err = openErr
		if err == nil {
			id = unit.ID
		}
	case "lookup", "open_return":
		unit, lookupErr := odm_service.LookupPackingUnit(ctx, taskID, code)
		err = lookupErr
		if err == nil {
			id = unit.ID
		}
		if action == "open_return" {
			mode = "return"
		}
	case "load":
		mode = "load"
		err = odm_service.AddPackingChild(ctx, taskID, id, ctx.Doer.ID, code)
	case "return":
		mode = "return"
		err = odm_service.ReturnPackingProduct(ctx, taskID, id, ctx.Doer.ID, 0, code)
	default:
		ctx.JSON(http.StatusBadRequest, map[string]string{"error": "未知的扫码操作"})
		return
	}
	if err != nil {
		workshopAPIError(ctx, err)
		return
	}
	workshopDetail(ctx, taskID, id, mode)
}

func ProductionAssistantSummary(ctx *context.Context) {
	if !workshopAPIAllowed(ctx) {
		return
	}
	task, err := odm_service.PackingTaskDetail(ctx, ctx.FormInt64("task_id"))
	if err != nil {
		workshopAPIError(ctx, err)
		return
	}
	summary, err := odm_service.GetPackingTaskSummary(ctx, task)
	if err != nil {
		workshopAPIError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, summary)
}

func ProductionAssistantDetail(ctx *context.Context) {
	if !workshopAPIAllowed(ctx) {
		return
	}
	workshopDetail(ctx, ctx.FormInt64("task_id"), ctx.PathParamInt64("id"), ctx.FormString("mode"))
}

func workshopDetail(ctx *context.Context, taskID, id int64, mode string) {
	if taskID <= 0 {
		ctx.JSON(http.StatusBadRequest, map[string]string{"error": "请先选择装箱任务"})
		return
	}
	row, err := odm_service.PackingDetail(ctx, id)
	if err != nil {
		workshopAPIError(ctx, err)
		return
	}
	if row.TaskID != taskID {
		ctx.JSON(http.StatusNotFound, map[string]string{"error": "当前装箱任务中查无此编码"})
		return
	}
	if mode == "return" && (row.Kind != odm_service.PackingInner || row.History == 0) {
		ctx.JSON(http.StatusBadRequest, map[string]string{"error": "请扫描有装箱记录的内箱码"})
		return
	}
	if mode == "load" && row.Kind == odm_service.PackingProduct {
		ctx.JSON(http.StatusBadRequest, map[string]string{"error": "请扫描容器码"})
		return
	}
	const pageSize = 20
	pages := max(1, int((row.History+pageSize-1)/pageSize))
	page := min(listPageNum(ctx, "page"), pages)
	children, err := odm_service.PackingChildren(ctx, id, page, pageSize)
	if err != nil {
		workshopAPIError(ctx, err)
		return
	}
	type workshopPackingView struct {
		odm_service.PackingRow
		DisplayCode       string
		DisplayParentCode string
	}
	asView := func(row odm_service.PackingRow) workshopPackingView {
		display := row.WithDisplayCodes()
		return workshopPackingView{PackingRow: row, DisplayCode: display.Code, DisplayParentCode: display.ParentCode}
	}
	childViews := make([]workshopPackingView, 0, len(children))
	for _, child := range children {
		childViews = append(childViews, asView(child))
	}
	ctx.JSON(http.StatusOK, map[string]any{"unit": asView(*row), "children": childViews, "page": page, "pages": pages})
}

// ProductionAssistantNotFound answers an unknown「美源车间」path inside the
// closed layout instead of the PLM 404 page.
func ProductionAssistantNotFound(ctx *context.Context) {
	RenderProductionAssistantMessage(ctx, http.StatusNotFound, "页面不存在", "该页面不存在，请返回美源车间首页。", true)
}
