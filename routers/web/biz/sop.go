// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package biz

import (
	"errors"
	"fmt"
	"net/http"

	biz_model "gitea.dev/models/biz"
	sop_catalog "gitea.dev/modules/biz/sop"
	"gitea.dev/modules/biz/terminology"
	"gitea.dev/services/biz/access"
	sop_service "gitea.dev/services/biz/sop"
	"gitea.dev/services/context"
)

type sopCard struct {
	sop_catalog.Template
	Blocked bool
}

func SOPs(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	types, err := sop_service.Types(ctx, scope)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	cards := make([]sopCard, 0, 2)
	for _, template := range sop_catalog.Templates() {
		preview, err := sop_service.Preview(ctx, scope, template.Code)
		if errors.Is(err, sop_service.ErrRequiredTypeDisabled) {
			cards = append(cards, sopCard{Template: template, Blocked: true})
		} else if err != nil {
			ctx.ServerErrorAuto(err)
			return
		} else {
			cards = append(cards, sopCard{Template: preview})
		}
	}
	writeErr := scope.RequireMasterData(ctx, true)
	if writeErr != nil && !errors.Is(writeErr, access.ErrDenied) {
		ctx.ServerErrorAuto(writeErr)
		return
	}
	ctx.Data["Title"] = terminology.Text(ctx.Locale.Language(), "sops")
	ctx.Data["SOPs"] = cards
	ctx.Data["IssueTypes"] = types
	ctx.Data["CanWriteTypes"] = writeErr == nil
	ctx.Data["PageIsBizSOP"] = true
	ctx.HTML(http.StatusOK, "biz/sops")
}

func IssueTypeEdit(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	if err := scope.RequireMasterData(ctx, true); err != nil {
		ctx.HTTPError(http.StatusForbidden)
		return
	}
	types, err := sop_service.Types(ctx, scope)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	for _, issueType := range types {
		if issueType.Code == ctx.PathParam("code") {
			renderIssueType(ctx, issueType, http.StatusOK, "")
			return
		}
	}
	ctx.HTTPError(http.StatusNotFound)
}

func IssueTypeSave(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	fields := sop_service.TypeFields{Name: ctx.FormTrim("name"), Disabled: ctx.FormBool("disabled"), TemplatePath: ctx.FormTrim("template_path"), DefaultDescription: ctx.FormString("default_description")}
	err := sop_service.UpdateType(ctx, scope, ctx.PathParam("code"), ctx.FormInt64("version"), fields)
	if err == nil {
		ctx.Redirect(fmt.Sprint(ctx.Data["BizRoot"])+"/sops", http.StatusSeeOther)
		return
	}
	if errors.Is(err, access.ErrDenied) {
		ctx.HTTPError(http.StatusForbidden)
		return
	}
	status, errorKey := http.StatusUnprocessableEntity, "invalid"
	if errors.Is(err, sop_service.ErrConflict) {
		status, errorKey = http.StatusConflict, "conflict"
	} else if !errors.Is(err, sop_service.ErrInvalid) {
		ctx.ServerErrorAuto(err)
		return
	}
	renderIssueType(ctx, &biz_model.IssueType{Code: ctx.PathParam("code"), Version: ctx.FormInt64("version"), Name: fields.Name, Disabled: fields.Disabled, TemplatePath: fields.TemplatePath, DefaultDescription: fields.DefaultDescription}, status, errorKey)
}

func renderIssueType(ctx *context.Context, issueType *biz_model.IssueType, status int, errorKey string) {
	ctx.Data["Title"] = terminology.Text(ctx.Locale.Language(), "edit_issue_type")
	ctx.Data["IssueType"] = issueType
	ctx.Data["FormError"] = errorKey
	ctx.Data["PageIsBizSOP"] = true
	ctx.HTML(status, "biz/issue_type")
}
