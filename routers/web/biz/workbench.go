// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package biz

import (
	"errors"
	"net/http"
	"net/url"

	"gitea.dev/models/organization"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/biz/terminology"
	"gitea.dev/modules/setting"
	"gitea.dev/services/biz/access"
	"gitea.dev/services/context"
)

func Workbench(ctx *context.Context) {
	orgs, err := organization.GetUserOrgsList(ctx, ctx.Doer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["PageIsBiz"] = true
	ctx.Data["Title"] = terminology.Text(ctx.Locale.Language(), "workbench")
	ctx.Data["BizOrgs"] = orgs
	ctx.HTML(http.StatusOK, "biz/workbench")
}

func prepare(ctx *context.Context) *access.Context {
	org, err := user_model.GetUserByName(ctx, ctx.PathParam("org"))
	if err != nil || !org.IsOrganization() {
		if err != nil && !user_model.IsErrUserNotExist(err) {
			ctx.ServerErrorAuto(err)
		} else {
			ctx.HTTPError(http.StatusNotFound)
		}
		return nil
	}
	scope, err := access.New(ctx, ctx.Doer, org.ID)
	if err != nil {
		accessError(ctx, err)
		return nil
	}
	if err := scope.RequireMasterData(ctx, false); err != nil {
		accessError(ctx, err)
		return nil
	}
	ctx.Data["PageIsBiz"] = true
	ctx.Data["BizOrg"] = org
	ctx.Data["BizRoot"] = setting.AppSubURL + "/-/biz/" + url.PathEscape(org.Name)
	ctx.Data["BizNativeRoot"] = setting.AppSubURL + "/org/" + url.PathEscape(org.Name)
	return scope
}

func Enterprise(ctx *context.Context) {
	if prepare(ctx) == nil {
		return
	}
	ctx.Data["Title"] = terminology.Text(ctx.Locale.Language(), "workbench")
	ctx.HTML(http.StatusOK, "biz/enterprise")
}

func accessError(ctx *context.Context, err error) {
	if errors.Is(err, access.ErrDenied) {
		ctx.HTTPError(http.StatusNotFound)
	} else {
		ctx.ServerErrorAuto(err)
	}
}
