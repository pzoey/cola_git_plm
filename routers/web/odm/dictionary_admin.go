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
	id := ctx.PathParamInt64("id")
	if id <= 0 && ctx.PathParam("id") != "" {
		ctx.NotFound()
		return
	}

	const panelHeader = "X-ODM-Linked-Grid"
	ctx.RespHeader().Add("Vary", panelHeader)
	onlyItems := ctx.Req.Header.Get(panelHeader) == "panel"
	if !onlyItems || id == 0 {
		dictionaries, err := odm_model.ListDictionaries(ctx)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["Dictionaries"] = dictionaries
		if id == 0 && len(dictionaries) > 0 {
			id = dictionaries[0].ID
		}
	}

	if id > 0 {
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
		grid := odm_service.BuildListGrid(ctx, odm_service.ListGridOptions{
			Code: "dictionary_item", Action: dictionaryAdminURL(id), Query: ctx.Req.URL.Query(),
		})
		query := strings.ToLower(grid.Keyword)
		matched := make([]odm_model.DictionaryItem, 0, len(items))
		for _, item := range items {
			if strings.Contains(strings.ToLower(item.Code), query) || strings.Contains(strings.ToLower(item.Label), query) {
				matched = append(matched, item)
			}
		}
		ctx.Data["Dictionary"] = dictionary
		ctx.Data["DictionaryURL"] = dictionaryAdminURL(id)
		ctx.Data["DictionaryItems"], ctx.Data["DictionaryItemsPager"] = paginateList(ctx, "dictionary_item", "page", matched)
		ctx.Data["DictionaryItemsGrid"] = grid
		ctx.Data["DictionaryItemsToolbar"] = &listToolbar{
			Placeholder:  "搜索字典值",
			ModalActions: []listToolbarModal{{Target: "#dictionary-item-new", Label: "新增字典值", Icon: "octicon-plus"}},
		}
	}

	if onlyItems {
		ctx.HTML(http.StatusOK, "admin/odm/dictionary_items")
		return
	}
	ctx.Data["Title"] = "数据字典"
	ctx.Data["PageIsAdminODMDictionaries"] = true
	ctx.Data["DictionariesToolbar"] = &listToolbar{
		ModalActions: []listToolbarModal{{Target: "#dictionary-new", Label: "新增字典", Icon: "octicon-plus"}},
	}
	ctx.HTML(http.StatusOK, "admin/odm/dictionaries")
}

func AdminDictionarySave(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if id <= 0 && ctx.PathParam("id") != "" {
		ctx.NotFound()
		return
	}
	input := odm_model.Dictionary{
		Code: ctx.FormTrim("code"), Name: ctx.FormTrim("name"),
		Description: ctx.FormTrim("description"), Enabled: ctx.FormTrim("enabled") == "true",
	}
	if err := odm_service.SaveDictionary(ctx, id, input); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("字典已保存")
		if id == 0 {
			dictionaries, err := odm_model.ListDictionariesByCode(ctx, []string{input.Code})
			if err == nil && len(dictionaries) == 1 {
				id = dictionaries[0].ID
			}
		}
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
		ctx.Flash.Success("字典值已保存")
	}
	ctx.Redirect(dictionaryAdminURL(dictionaryID))
}
