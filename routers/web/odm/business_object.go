// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const tplAdminBusinessObjectList templates.TplName = "admin/odm/business_object_list"

// AdminBusinessObjectList renders the read-only view of the business object
// registry. Codes, models and tables are source-defined and never editable here.
func AdminBusinessObjectList(ctx *context.Context) {
	page := ctx.FormInt("page")
	if page <= 0 {
		page = 1
	}
	pageSize := setting.UI.Admin.UserPagingNum
	if pageSize <= 0 {
		pageSize = 20
	}

	keyword := ctx.FormTrim("q")
	objectType := ctx.FormTrim("object_type")
	registered := ctx.FormTrim("registered")

	objects, total, err := odm_service.ListBusinessObjects(ctx, odm_model.BusinessObjectListOptions{
		Keyword:    keyword,
		ObjectType: objectType,
		Registered: registered,
		Page:       page,
		PageSize:   pageSize,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	registeredCount, err := odm_service.CountBusinessObjectsByRegistration(ctx, true)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	unregisteredCount, err := odm_service.CountBusinessObjectsByRegistration(ctx, false)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	objectNames, err := odm_service.BusinessObjectNameMap(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "业务对象注册"
	ctx.Data["Objects"] = objects
	ctx.Data["Keyword"] = keyword
	ctx.Data["ObjectType"] = objectType
	ctx.Data["Registered"] = registered
	ctx.Data["Total"] = total
	ctx.Data["RegisteredCount"] = registeredCount
	ctx.Data["UnregisteredCount"] = unregisteredCount
	ctx.Data["ResolverNames"] = odm_service.ListDataPermissionResolvers()
	ctx.Data["ObjectNames"] = objectNames

	ctx.Data["PageIsAdminODMBusinessObjects"] = true
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).
		TotalCount(total).
		PerPageLimit(pageSize).
		CurPage(page).
		Build()

	ctx.HTML(http.StatusOK, tplAdminBusinessObjectList)
}
