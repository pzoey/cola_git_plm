// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package biz

import (
	"errors"
	"net/http"
	"slices"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	"gitea.dev/models/perm"
	"gitea.dev/models/unit"
	schema "gitea.dev/modules/biz/composition"
	"gitea.dev/modules/biz/terminology"
	"gitea.dev/modules/git"
	"gitea.dev/services/biz/access"
	composition_service "gitea.dev/services/biz/composition"
	"gitea.dev/services/biz/material"
	"gitea.dev/services/biz/product"
	"gitea.dev/services/context"

	"github.com/google/uuid"
)

func Composition(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	snapshot, err := composition_service.Read(ctx, scope, ctx.PathParamInt64("id"), ctx.FormTrim("ref"))
	if err != nil {
		compositionError(ctx, err)
		return
	}
	view := ctx.FormTrim("view")
	if view != "csv" {
		view = "table"
	}
	renderComposition(ctx, scope, snapshot, snapshot.Rows, snapshot.CSV, view, nil, http.StatusOK, "")
}

func CompositionPreview(ctx *context.Context) {
	ctx.Req.Body = http.MaxBytesReader(ctx.Resp, ctx.Req.Body, 2*schema.MaxBytes)
	if err := ctx.Req.ParseForm(); err != nil {
		ctx.HTTPError(http.StatusUnprocessableEntity)
		return
	}
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	_, repo, err := product.Get(ctx, scope, ctx.PathParamInt64("id"))
	if err != nil {
		productError(ctx, err)
		return
	}
	if _, err := scope.RequireRepository(ctx, repo.ID, unit.TypeCode, perm.AccessModeWrite); err != nil {
		accessError(ctx, err)
		return
	}
	sha := ctx.FormTrim("sha")
	if _, err := git.NewIDFromString(sha); err != nil {
		ctx.HTTPError(http.StatusUnprocessableEntity)
		return
	}
	snapshot, err := composition_service.Read(ctx, scope, ctx.PathParamInt64("id"), sha)
	if err != nil {
		compositionError(ctx, err)
		return
	}
	source := ctx.FormTrim("source")
	view := ctx.FormTrim("view")
	if view != "csv" {
		view = "table"
	}
	rows := snapshot.Rows
	content := ctx.FormString("content")
	var preview *composition_service.Preview
	switch source {
	case "csv":
		preview, err = composition_service.FromCSV(ctx, scope, snapshot.Rows, content)
	case "table":
		rows, err = compositionFormRows(ctx)
		if err == nil {
			remove := ctx.FormTrim("remove")
			rows = slices.DeleteFunc(rows, func(r schema.Row) bool { return remove != "" && r.LineID == remove })
			if ctx.FormTrim("action") == "add" {
				var m *biz.Material
				m, err = material.Get(ctx, scope, ctx.FormInt64("material_id"))
				if err == nil {
					if m.Disabled {
						err = schema.ErrInvalid
					} else {
						rows = append(rows, schema.Row{LineID: uuid.NewString(), MaterialCode: m.Code, MaterialName: m.Name, Specification: m.Spec, Quantity: "1", Unit: m.Unit})
					}
				}
			}
			if err == nil {
				preview, err = composition_service.FromRows(ctx, scope, snapshot.Rows, rows)
			}
		}
	default:
		err = schema.ErrInvalid
	}
	if err != nil {
		if !composition_service.IsInvalid(err) && !errors.Is(err, material.ErrNotFound) {
			accessError(ctx, err)
			return
		}
		if source != "csv" {
			source = "table"
			content = snapshot.CSV
		}
		renderComposition(ctx, scope, snapshot, rows, content, source, nil, http.StatusUnprocessableEntity, "invalid_composition")
		return
	}
	renderComposition(ctx, scope, snapshot, preview.Rows, preview.CSV, view, preview, http.StatusOK, "")
}

func compositionFormRows(ctx *context.Context) ([]schema.Row, error) {
	if err := ctx.Req.ParseForm(); err != nil {
		return nil, schema.ErrInvalid
	}
	names := []string{"line_id", "material_code", "material_name", "specification", "quantity", "unit", "note"}
	values := make([][]string, len(names))
	for i, name := range names {
		values[i] = ctx.Req.PostForm[name]
		if len(values[i]) != len(values[0]) || len(values[i]) > schema.MaxRows {
			return nil, schema.ErrInvalid
		}
	}
	rows := make([]schema.Row, len(values[0]))
	for i := range rows {
		rows[i] = schema.Row{LineID: values[0][i], MaterialCode: values[1][i], MaterialName: values[2][i], Specification: values[3][i], Quantity: values[4][i], Unit: values[5][i], Note: values[6][i]}
	}
	return rows, nil
}

func renderComposition(ctx *context.Context, scope *access.Context, snapshot *composition_service.Snapshot, rows []schema.Row, csv, view string, preview *composition_service.Preview, status int, errorKey string) {
	p, repo, err := product.Get(ctx, scope, ctx.PathParamInt64("id"))
	if err != nil {
		productError(ctx, err)
		return
	}
	_, writeErr := scope.RequireRepository(ctx, repo.ID, unit.TypeCode, perm.AccessModeWrite)
	if writeErr != nil && !errors.Is(writeErr, access.ErrDenied) {
		ctx.ServerErrorAuto(writeErr)
		return
	}
	ctx.Data["Title"] = terminology.Text(ctx.Locale.Language(), "composition")
	ctx.Data["Product"], ctx.Data["Snapshot"], ctx.Data["Rows"], ctx.Data["CSV"] = p, snapshot, rows, csv
	ctx.Data["View"], ctx.Data["Preview"], ctx.Data["FormError"], ctx.Data["CanPreview"] = view, preview, errorKey, writeErr == nil
	ctx.Data["PageIsBizProducts"] = true
	if writeErr == nil {
		materials, _, err := material.List(ctx, scope, material.ListOptions{ListOptions: db.ListOptions{Page: 1, PageSize: 50}, ActiveOnly: true, Query: ctx.FormTrim("material_query")})
		if err != nil {
			accessError(ctx, err)
			return
		}
		ctx.Data["Materials"], ctx.Data["MaterialQuery"] = materials, ctx.FormTrim("material_query")
	}
	ctx.HTML(status, "biz/composition")
}

func compositionError(ctx *context.Context, err error) {
	if errors.Is(err, product.ErrNotFound) || errors.Is(err, access.ErrDenied) {
		ctx.HTTPError(http.StatusNotFound)
	} else if composition_service.IsInvalid(err) {
		ctx.HTTPError(http.StatusUnprocessableEntity, terminology.Text(ctx.Locale.Language(), "invalid_composition"))
	} else {
		ctx.ServerErrorAuto(err)
	}
}
