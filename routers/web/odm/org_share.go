// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/modules/util"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// Organization share rules page (T33 ORG-04, menu admin_org_share). It lives
// in the admin area but is authorized by the menu grant (menu guard) and the
// button odm:admin_org_share:manage on every write, like admin_users.

const tplOrgShares templates.TplName = "admin/odm/org_shares"

const orgSharePerm = "odm:admin_org_share:manage"

func orgShareURL() string { return setting.AppSubURL + "/-/admin/odm/org-shares" }

// OrgSharesPage lists the rules with the edit dialogs.
func OrgSharesPage(ctx *context.Context) {
	rules, err := odm_service.ListOrgShareRules(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	departments, err := odm_service.ListOrgShareDepartments(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	canManage := hasPerm(ctx, orgSharePerm)
	ctx.Data["Title"] = "组织共享规则"
	ctx.Data["PageIsAdmin"] = true
	ctx.Data["PageIsAdminODMOrgShares"] = true
	ctx.Data["CurrentURL"] = ctx.Req.URL.RequestURI()
	ctx.Data["OrgShareRules"], ctx.Data["OrgSharePager"] = paginateList(ctx, "org_share", "page", rules)
	ctx.Data["OrgShareDepartments"] = departments
	ctx.Data["OrgShareObjects"] = odm_service.ShareableBusinessObjects()
	ctx.Data["OrgShareCanManage"] = canManage
	toolbar := &listToolbar{}
	if canManage {
		toolbar.ModalActions = []listToolbarModal{{Target: "#org-share-new", Label: "新增共享规则", Icon: "octicon-plus"}}
	}
	ctx.Data["OrgShareToolbar"] = toolbar
	ctx.HTML(http.StatusOK, tplOrgShares)
}

// OrgShareSave creates (no id) or updates a rule.
func OrgShareSave(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 && ctx.PathParam("id") != "" {
		ctx.NotFound()
		return
	}
	source, _ := strconv.ParseInt(ctx.FormTrim("source_department_id"), 10, 64)
	target, _ := strconv.ParseInt(ctx.FormTrim("target_department_id"), 10, 64)
	if err := ctx.Req.ParseForm(); err != nil {
		ctx.Flash.Error("提交内容无效")
		ctx.Redirect(orgShareURL())
		return
	}
	err := odm_service.SaveOrgShareRule(ctx, ctx.Doer, id, odm_service.OrgShareRuleInput{
		Name: ctx.FormTrim("name"), SourceDepartmentID: source, TargetDepartmentID: target,
		Enabled: ctx.FormTrim("enabled") == "true", Description: ctx.FormTrim("description"),
		ObjectCodes: ctx.Req.Form["object_code"],
	})
	if err != nil {
		orgShareFlashError(ctx, "Save organization share rule", err)
	} else {
		ctx.Flash.Success("共享规则已保存，立即生效")
	}
	ctx.Redirect(orgShareURL())
}

// OrgShareDelete removes a rule.
func OrgShareDelete(ctx *context.Context) {
	if err := odm_service.DeleteOrgShareRule(ctx, ctx.PathParamInt64("id")); err != nil {
		orgShareFlashError(ctx, "Delete organization share rule", err)
	} else {
		ctx.Flash.Success("共享规则已删除，立即失效")
	}
	ctx.Redirect(orgShareURL())
}

func orgShareFlashError(ctx *context.Context, action string, err error) {
	if errors.Is(err, util.ErrInvalidArgument) {
		ctx.Flash.Error(strings.TrimSuffix(err.Error(), ": "+util.ErrInvalidArgument.Error()))
		return
	}
	log.Error("%s: %v", action, err)
	ctx.Flash.Error("共享规则操作失败")
}
