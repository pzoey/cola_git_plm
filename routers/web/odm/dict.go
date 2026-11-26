// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"
	"strconv"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
)

const tplAdminODMDicts templates.TplName = "admin/odm/dict_list"

// dictData loads every dictionary option once and derives the key→label maps
// templates use for display, so a page does not query per field.
func dictData(ctx *context.Context) (map[string]map[string]string, map[string][]*odm_model.DictItem, error) {
	options, err := odm_model.ListAllDictItems(ctx)
	if err != nil {
		return nil, nil, err
	}
	labels := make(map[string]map[string]string, len(options))
	for dictType, items := range options {
		names := make(map[string]string, len(items))
		for _, item := range items {
			names[item.ItemKey] = item.ItemName
		}
		labels[dictType] = names
	}
	return labels, options, nil
}

// loadDictBundle puts the options and labels on ctx.Data; returns false after
// rendering the error page.
func loadDictBundle(ctx *context.Context) bool {
	labels, options, err := dictData(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	ctx.Data["DictLabels"] = labels
	ctx.Data["DictOptions"] = options
	return true
}

// AdminODMDicts lists every dictionary type and its items.
func AdminODMDicts(ctx *context.Context) {
	options, err := odm_model.ListAllDictItems(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	groups := make([]map[string]any, 0, len(odm_model.DictTypeLabels))
	for _, item := range odm_model.DictTypeLabels {
		items := options[item.Type]
		groups = append(groups, map[string]any{
			"Type":  item.Type,
			"Label": item.Label,
			"Items": items,
		})
	}
	ctx.Data["Title"] = "数据字典"
	ctx.Data["PageIsAdminODMDicts"] = true
	ctx.Data["Groups"] = groups
	ctx.HTML(http.StatusOK, tplAdminODMDicts)
}

// AdminODMDictItemCreate adds one option to a dictionary type.
func AdminODMDictItemCreate(ctx *context.Context) {
	sortOrder, _ := strconv.Atoi(ctx.FormTrim("sort_order"))
	item := &odm_model.DictItem{
		DictType:  ctx.FormTrim("dict_type"),
		ItemKey:   ctx.FormTrim("item_key"),
		ItemName:  ctx.FormTrim("item_name"),
		SortOrder: sortOrder,
		Enabled:   ctx.FormString("enabled") != "false",
	}
	if err := odm_model.CreateDictItem(ctx, item); err != nil {
		ctx.Flash.Error(err.Error(), true)
	} else {
		ctx.Flash.Success("字典项已新增")
	}
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/dicts")
}

// AdminODMDictItemUpdate renames or reorders an option.
func AdminODMDictItemUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	sortOrder, _ := strconv.Atoi(ctx.FormTrim("sort_order"))
	item := &odm_model.DictItem{
		ID:        id,
		ItemName:  ctx.FormTrim("item_name"),
		SortOrder: sortOrder,
		Enabled:   ctx.FormString("enabled") != "false",
	}
	if err := odm_model.UpdateDictItem(ctx, item); err != nil {
		ctx.Flash.Error(err.Error(), true)
	} else {
		ctx.Flash.Success("字典项已更新")
	}
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/dicts")
}

// AdminODMDictItemDelete removes an option that is not referenced any more.
func AdminODMDictItemDelete(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		ctx.NotFound()
		return
	}
	if err := odm_model.DeleteDictItem(ctx, id); err != nil {
		ctx.Flash.Error(err.Error(), true)
	} else {
		ctx.Flash.Success("字典项已删除")
	}
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/dicts")
}
