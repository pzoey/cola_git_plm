// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package biz

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"gitea.dev/models/db"
	"gitea.dev/modules/biz/terminology"
	"gitea.dev/services/biz/access"
	"gitea.dev/services/biz/material"
	"gitea.dev/services/context"

	"github.com/google/uuid"
)

type materialForm struct {
	material.Fields
	ID      int64
	Version int64
	Code    string
}

func Materials(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	page := max(1, ctx.FormInt("page"))
	query := ctx.FormTrim("q")
	active := ctx.FormBool("active")
	options := material.ListOptions{ListOptions: db.ListOptions{Page: page, PageSize: 50}, Query: query, ActiveOnly: active}
	options.SetDefaultValues()
	items, count, err := material.List(ctx, scope, options)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	writeErr := scope.RequireMasterData(ctx, true)
	if writeErr != nil && !errors.Is(writeErr, access.ErrDenied) {
		ctx.ServerErrorAuto(writeErr)
		return
	}
	ctx.Data["Title"] = terminology.Text(ctx.Locale.Language(), "materials")
	ctx.Data["Materials"] = items
	ctx.Data["Count"] = count
	ctx.Data["CanWriteMaterials"] = writeErr == nil
	ctx.Data["Query"] = query
	ctx.Data["ActiveOnly"] = active
	values := url.Values{"q": {query}, "active": {strconv.FormatBool(active)}}
	if page > 1 {
		values.Set("page", strconv.Itoa(page-1))
		ctx.Data["PreviousPage"] = "?" + values.Encode()
	}
	if int64(page)*int64(options.PageSize) < count {
		values.Set("page", strconv.Itoa(page+1))
		ctx.Data["NextPage"] = "?" + values.Encode()
	}
	ctx.HTML(http.StatusOK, "biz/materials")
}

func MaterialOptions(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	items, count, err := material.List(ctx, scope, material.ListOptions{ListOptions: db.ListOptions{Page: max(1, ctx.FormInt("page")), PageSize: 50}, Query: ctx.FormTrim("q"), ActiveOnly: true})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	type option struct {
		ID   int64  `json:"id"`
		Code string `json:"code"`
		Name string `json:"name"`
		Spec string `json:"spec"`
		Unit string `json:"unit"`
	}
	options := make([]option, 0, len(items))
	for _, m := range items {
		options = append(options, option{ID: m.ID, Code: m.Code, Name: m.Name, Spec: m.Spec, Unit: m.Unit})
	}
	ctx.JSON(http.StatusOK, struct {
		Items []option `json:"items"`
		Total int64    `json:"total"`
	}{Items: options, Total: count})
}

func MaterialNew(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	if err := scope.RequireMasterData(ctx, true); err != nil {
		ctx.HTTPError(http.StatusForbidden)
		return
	}
	renderMaterialForm(ctx, materialForm{}, http.StatusOK, "")
}

func MaterialEdit(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	if err := scope.RequireMasterData(ctx, true); err != nil {
		ctx.HTTPError(http.StatusForbidden)
		return
	}
	m, err := material.Get(ctx, scope, ctx.PathParamInt64("id"))
	if errors.Is(err, material.ErrNotFound) {
		ctx.HTTPError(http.StatusNotFound)
		return
	} else if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	renderMaterialForm(ctx, materialForm{ID: m.ID, Version: m.Version, Code: m.Code, Fields: material.Fields{Name: m.Name, Category: m.Category, Spec: m.Spec, Unit: m.Unit, Notes: m.Notes, Disabled: m.Disabled}}, http.StatusOK, "")
}

func MaterialSave(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	if err := scope.RequireMasterData(ctx, true); err != nil {
		ctx.HTTPError(http.StatusForbidden)
		return
	}
	form := materialForm{
		ID: ctx.PathParamInt64("id"), Version: ctx.FormInt64("version"), Code: ctx.FormTrim("code"),
		Fields: material.Fields{Name: ctx.FormTrim("name"), Category: ctx.FormTrim("category"), Spec: ctx.FormTrim("spec"), Unit: ctx.FormTrim("unit"), Notes: ctx.FormString("notes"), Disabled: ctx.FormBool("disabled")},
	}
	var err error
	if ctx.PathParam("id") == "" {
		_, err = material.Create(ctx, scope, form.Code, form.Fields, uuid.NewString())
	} else {
		err = material.Update(ctx, scope, form.ID, form.Version, form.Fields, uuid.NewString())
	}
	if err == nil {
		ctx.Redirect(fmt.Sprint(ctx.Data["BizRoot"])+"/materials", http.StatusSeeOther)
		return
	}
	switch {
	case errors.Is(err, material.ErrInvalid):
		renderMaterialForm(ctx, form, http.StatusUnprocessableEntity, "invalid")
	case errors.Is(err, material.ErrDuplicate):
		renderMaterialForm(ctx, form, http.StatusConflict, "duplicate")
	case errors.Is(err, material.ErrConflict):
		renderMaterialForm(ctx, form, http.StatusConflict, "conflict")
	default:
		ctx.ServerErrorAuto(err)
	}
}

func renderMaterialForm(ctx *context.Context, form materialForm, status int, errorKey string) {
	key := "new_material"
	if form.ID != 0 {
		key = "edit_material"
	}
	ctx.Data["Title"] = terminology.Text(ctx.Locale.Language(), key)
	ctx.Data["Form"] = form
	ctx.Data["FormError"] = errorKey
	ctx.HTML(status, "biz/material_form")
}
