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
	"strings"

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
	ctx.Data["CurrentURL"] = ctx.Req.URL.RequestURI()
	pendingCount, err := odm_service.CountOrgPendingChanges(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	leaderChanges, err := odm_service.ListOrgLeaderChanges(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["OrgLeaderChanges"] = leaderChanges
	ctx.Data["OrgPendingCount"] = pendingCount + int64(len(leaderChanges))
	// T33 ORG-02 views: 「待处理」 lists DingTalk changes waiting for the
	// administrator, 「异常清单」 lists accounts with incomplete organization data.
	switch view := ctx.FormTrim("view"); view {
	case "pending":
		items, err := odm_service.ListOrgPendingChanges(ctx)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["OrgUsersView"] = view
		ctx.Data["OrgPending"], ctx.Data["OrgPendingPager"] = paginateList(ctx, "org_pending", "page", items)
	case "exceptions":
		items, err := odm_service.ListOrganizationExceptions(ctx)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["OrgUsersView"] = view
		ctx.Data["OrgExceptions"], ctx.Data["OrgExceptionsPager"] = paginateList(ctx, "org_exception", "page", items)
	default:
		ctx.Data["OrgUsersView"] = "people"
	}
	ctx.HTML(http.StatusOK, tplOrgUsers)
}

// OrgLeaderConfirm applies the DingTalk leader of a department whose current
// leader is still employed (button odm:admin_users:confirm-department).
func OrgLeaderConfirm(ctx *context.Context) {
	target := setting.AppSubURL + "/-/admin/users?view=pending"
	if err := odm_service.ConfirmOrgLeaderChange(ctx, ctx.PathParamInt64("id")); err != nil {
		if errors.Is(err, util.ErrInvalidArgument) {
			ctx.Flash.Error(strings.TrimSuffix(err.Error(), ": "+util.ErrInvalidArgument.Error()))
		} else {
			log.Error("Confirm DingTalk department leader: %v", err)
			ctx.Flash.Error("确认部门负责人失败")
		}
		ctx.Redirect(target)
		return
	}
	ctx.Flash.Success("已采用钉钉部门负责人")
	ctx.Redirect(target)
}

// OrgPendingConfirmDepartment confirms the main department of a person whose
// DingTalk main department could not be determined (button
// odm:admin_users:confirm-department, checked by the route).
func OrgPendingConfirmDepartment(ctx *context.Context) {
	target := setting.AppSubURL + "/-/admin/users?view=pending"
	departmentID, _ := strconv.ParseInt(ctx.FormTrim("department_id"), 10, 64)
	if departmentID <= 0 {
		ctx.Flash.Error("请选择主部门")
		ctx.Redirect(target)
		return
	}
	if err := odm_service.ConfirmOrgMainDepartment(ctx, ctx.Doer, ctx.PathParamInt64("id"), departmentID); err != nil {
		switch {
		case errors.Is(err, util.ErrInvalidArgument):
			ctx.Flash.Error(strings.TrimSuffix(err.Error(), ": "+util.ErrInvalidArgument.Error()))
		case errors.Is(err, util.ErrNotExist):
			ctx.Flash.Error("部门不存在")
		default:
			log.Error("Confirm DingTalk main department: %v", err)
			ctx.Flash.Error("确认主部门失败")
		}
		ctx.Redirect(target)
		return
	}
	ctx.Flash.Success("已确认主部门；已有部门的账户会列为调动待处理，办理交接后生效")
	ctx.Redirect(target)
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
// successors, the records to hand over (open work tasks included, with their
// first rows) and the pending approvals that move to the successor.
func OffboardingPreview(ctx *context.Context) {
	preview, err := odm_service.PreviewOffboarding(ctx, ctx.Doer, ctx.PathParamInt64("id"))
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
		message += fmt.Sprintf("；%d 条待处理审批已转办给继承人", n)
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
