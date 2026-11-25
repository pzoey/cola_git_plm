// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"

	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const tplAdminDataRightList templates.TplName = "admin/odm/data_right_list"

// AdminDataRightList renders the data visibility configuration of registered
// business objects. Codes and objects come from the source registry; only the
// visibility and enabled switch are editable here.
func AdminDataRightList(ctx *context.Context) {
	page, err := odm_service.ListDataRightConfigs(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "数据权限配置"
	ctx.Data["MainObjects"] = page.Main
	ctx.Data["SubObjects"] = page.Sub
	ctx.Data["Visibilities"] = dataVisibilityOptions()
	ctx.Data["PageIsAdminODMDataRights"] = true

	ctx.HTML(http.StatusOK, tplAdminDataRightList)
}

// AdminDataRightSave updates the visibility and enabled switch of one seeded
// configuration. It never creates a row, so unregistered objects cannot be
// configured from the page.
func AdminDataRightSave(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}

	visibility := ctx.FormString("visibility")
	enabled := ctx.FormBool("enabled")

	if err := odm_service.UpdateDataRightConfig(ctx, ctx.Doer, id, visibility, enabled); err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/-/admin/odm/data-rights")
		return
	}

	ctx.Flash.Success("数据权限配置已保存")
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/data-rights")
}

type dataVisibilityOption struct {
	Value string
	Name  string
}

func dataVisibilityOptions() []dataVisibilityOption {
	options := make([]dataVisibilityOption, 0, 4)
	for _, visibility := range odm_service.DataVisibilityOptions() {
		options = append(options, dataVisibilityOption{Value: visibility, Name: odm_service.DataVisibilityName(visibility)})
	}
	return options
}
