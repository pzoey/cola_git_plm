// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const dictionaryAdminRoute = "/-/admin/odm/dictionaries"

func dictionaryAdminURL(id int64) string {
	base := setting.AppSubURL + dictionaryAdminRoute
	if id > 0 {
		return base + "/" + strconv.FormatInt(id, 10)
	}
	return base
}

func AdminDictionaries(ctx *context.Context) {
	dictionaries, err := odm_model.ListDictionaries(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "数据字典"
	ctx.Data["PageIsAdminODMDictionaries"] = true
	ctx.Data["Dictionaries"] = dictionaries
	if ctx.PathParam("id") != "" {
		id := ctx.PathParamInt64("id")
		if id <= 0 {
			ctx.NotFound()
			return
		}
		dictionary, err := odm_model.GetDictionaryByID(ctx, id)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		if dictionary == nil {
			ctx.NotFound()
			return
		}
		items, err := odm_model.ListDictionaryItems(ctx, []int64{id})
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		query := strings.ToLower(ctx.FormTrim("q"))
		matched := make([]odm_model.DictionaryItem, 0, len(items))
		for _, item := range items {
			if strings.Contains(strings.ToLower(item.Code), query) || strings.Contains(strings.ToLower(item.Label), query) {
				matched = append(matched, item)
			}
		}
		ctx.Data["Dictionary"], ctx.Data["DictionaryItems"], ctx.Data["Query"] = dictionary, matched, ctx.FormTrim("q")
	}
	ctx.HTML(http.StatusOK, "admin/odm/dictionaries")
}

func AdminDictionarySave(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 && ctx.PathParam("id") != "" {
		ctx.NotFound()
		return
	}
	err := odm_service.SaveDictionary(ctx, id, odm_model.Dictionary{
		Code: ctx.FormTrim("code"), Name: ctx.FormTrim("name"),
		Description: ctx.FormTrim("description"), Enabled: ctx.FormTrim("enabled") == "true",
	})
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("字典已保存")
	}
	ctx.Redirect(dictionaryAdminURL(id))
}

func AdminDictionaryItemSave(ctx *context.Context) {
	dictionaryID := ctx.PathParamInt64("id")
	itemID := ctx.PathParamInt64("item_id")
	if dictionaryID <= 0 || (itemID <= 0 && ctx.PathParam("item_id") != "") {
		ctx.NotFound()
		return
	}
	order, err := strconv.Atoi(ctx.FormTrim("sort_order"))
	if err != nil {
		ctx.Flash.Error("请填写有效的排序")
		ctx.Redirect(dictionaryAdminURL(dictionaryID))
		return
	}
	err = odm_service.SaveDictionaryItem(ctx, dictionaryID, itemID, odm_model.DictionaryItem{
		Code: ctx.FormTrim("code"), Label: ctx.FormTrim("label"),
		SortOrder: order, Enabled: ctx.FormTrim("enabled") == "true",
	})
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("选项已保存")
	}
	ctx.Redirect(dictionaryAdminURL(dictionaryID))
}
