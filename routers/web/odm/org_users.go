// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"

	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/modules/util"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const tplOrgUsers templates.TplName = "admin/odm/organization"

// orgUsersBodyMax caps the JSON body of the resignation form.
const orgUsersBodyMax = 16 << 10

// OrgUsersPage renders the organization user page (admin_users) in the admin
// layout. The menu guard has already checked the page grant; Token, digital
// employee and DingTalk provisioning entries are only shown to site
// administrators.
func OrgUsersPage(ctx *context.Context) {
	ctx.Data["Title"] = "组织用户管理"
	ctx.Data["PageIsAdmin"] = true
	ctx.Data["PageIsAdminUsers"] = true
	ctx.Data["OrgUsersSiteAdmin"] = user_model.DoerIsSiteAdminFullAccess(ctx.Doer)
	ctx.HTML(http.StatusOK, tplOrgUsers)
}

// OrgUsersLegacyRedirect sends the short-lived /odm/org-users address and the
// old /-/admin/odm/organization entry back to /-/admin/users.
func OrgUsersLegacyRedirect(ctx *context.Context) {
	target := setting.AppSubURL + "/-/admin/users"
	if ctx.Req.URL.RawQuery != "" {
		target += "?" + ctx.Req.URL.RawQuery
	}
	ctx.Redirect(target, http.StatusFound)
}

// orgUserTargetPath finds the person id of an account level data route, for
// example /organization/users/7/account.
var orgUserTargetPath = regexp.MustCompile(`/organization/users/(\d+)(?:/|$)`)

// OrgUsersDataGuard protects the data routes of the organization user page.
// Reads need only the page grant (checked by the menu guard because the
// routes live under the page path); writes also need odm:admin_users:manage.
// A person who is not a site administrator may not change a site
// administrator's account, organization data or DingTalk binding.
func OrgUsersDataGuard(ctx *context.Context) {
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
	if nav == nil {
		nav = odm_service.BuildNavigation(ctx, ctx.Doer, ctx.Req.URL.Path)
	}
	if !nav.Can("admin_users") {
		ctx.JSON(http.StatusForbidden, map[string]string{"message": "无访问权限：" + odm_service.MenuName("admin_users")})
		return
	}
	if ctx.Req.Method == http.MethodGet || ctx.Req.Method == http.MethodHead {
		return
	}
	if !hasPerm(ctx, "odm:admin_users:manage") {
		ctx.JSON(http.StatusForbidden, map[string]string{"message": "无操作权限：" + odm_service.PermsName("odm:admin_users:manage")})
		return
	}
	if user_model.DoerIsSiteAdminFullAccess(ctx.Doer) {
		return
	}
	if match := orgUserTargetPath.FindStringSubmatch(ctx.Req.URL.Path); match != nil {
		id, _ := strconv.ParseInt(match[1], 10, 64)
		if target, err := user_model.GetUserByID(ctx, id); err == nil && target.IsAdmin {
			ctx.JSON(http.StatusForbidden, map[string]string{"message": "系统管理员账户只能由系统管理员维护"})
			return
		}
	}
}

// OrgUsersDingTalkSettings tells the page whether DingTalk directory sync is
// on (the department tree is then read-only). Only the switch is returned;
// the integration settings stay on the site administrator page.
func OrgUsersDingTalkSettings(ctx *context.Context) {
	settings, err := odm_service.GetDingTalkSettings(ctx)
	if err != nil {
		log.Error("Organization user page DingTalk settings: %v", err)
		ctx.JSON(http.StatusInternalServerError, map[string]string{"message": "读取钉钉同步状态失败"})
		return
	}
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, map[string]bool{"enabled": settings.Enabled})
}

// OffboardingPreview answers the resignation dialog with the same department
// successors, the records to hand over and the open approval tasks.
func OffboardingPreview(ctx *context.Context) {
	preview, err := odm_service.PreviewOffboarding(ctx, ctx.PathParamInt64("id"))
	if err != nil {
		offboardingError(ctx, err)
		return
	}
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, preview)
}

// OffboardingSubmit performs the resignation handover of one person.
func OffboardingSubmit(ctx *context.Context) {
	var input odm_service.OffboardingInput
	decoder := json.NewDecoder(http.MaxBytesReader(ctx.Resp, ctx.Req.Body, orgUsersBodyMax))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil || decoder.Decode(new(any)) != io.EOF {
		ctx.JSON(http.StatusBadRequest, map[string]string{"message": "请求格式无效"})
		return
	}
	result, err := odm_service.ResignPerson(ctx, ctx.Doer, ctx.PathParamInt64("id"), input)
	if err != nil {
		offboardingError(ctx, err)
		return
	}
	moved := int64(0)
	for _, item := range result.Items {
		moved += item.Count
	}
	message := fmt.Sprintf("已办理离职，%d 条业务数据已转移给继承人", moved)
	if n := len(result.PendingApprovals); n > 0 {
		message += fmt.Sprintf("；%d 条待处理审批未转移，请到审批管理处理", n)
	}
	ctx.Flash.Success(message)
	ctx.JSON(http.StatusOK, map[string]any{"message": message, "result": result})
}

func offboardingError(ctx *context.Context, err error) {
	switch {
	case errors.Is(err, util.ErrInvalidArgument):
		ctx.JSON(http.StatusUnprocessableEntity, map[string]string{"message": err.Error()})
	case errors.Is(err, util.ErrNotExist):
		ctx.JSON(http.StatusNotFound, map[string]string{"message": "人员账号不存在"})
	default:
		log.Error("Offboarding: %v", err)
		ctx.JSON(http.StatusInternalServerError, map[string]string{"message": "办理离职失败"})
	}
}
