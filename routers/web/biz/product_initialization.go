// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package biz

import (
	"errors"
	"fmt"
	"net/http"

	"gitea.dev/modules/biz/terminology"
	"gitea.dev/services/biz/access"
	"gitea.dev/services/biz/product"
	"gitea.dev/services/context"

	"github.com/google/uuid"
)

type productInitializationForm struct {
	product.InitializeOptions
}

func ProductNew(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	if err := scope.RequireMasterData(ctx, true); err != nil {
		ctx.HTTPError(http.StatusForbidden)
		return
	}
	renderProductInitialization(ctx, productInitializationForm{InitializeOptions: product.InitializeOptions{Fields: product.Fields{OwnerID: ctx.Doer.ID}, RequestID: uuid.NewString()}}, http.StatusOK, "")
}

func ProductCreate(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	if err := scope.RequireMasterData(ctx, true); err != nil {
		ctx.HTTPError(http.StatusForbidden)
		return
	}
	form := productInitializationForm{InitializeOptions: product.InitializeOptions{Fields: product.Fields{Name: ctx.FormTrim("name"), Category: ctx.FormTrim("category"), OwnerID: ctx.Doer.ID}, Code: ctx.FormTrim("code"), RequestID: ctx.FormTrim("request_id")}}
	op, err := product.Initialize(ctx, scope, form.InitializeOptions)
	if err == nil {
		ctx.Redirect(fmt.Sprintf("%s/products/%d", ctx.Data["BizRoot"], op.ProductID), http.StatusSeeOther)
		return
	}
	if op != nil {
		ctx.Data["InitializationRequest"] = op.RequestID
		renderProductInitialization(ctx, form, http.StatusConflict, "initialization_pending")
		return
	}
	switch {
	case errors.Is(err, product.ErrInvalid):
		renderProductInitialization(ctx, form, http.StatusUnprocessableEntity, "invalid")
	case errors.Is(err, product.ErrDuplicate):
		renderProductInitialization(ctx, form, http.StatusConflict, "duplicate_product")
	case errors.Is(err, product.ErrInitializationChanged):
		renderProductInitialization(ctx, form, http.StatusConflict, "initialization_changed")
	default:
		productError(ctx, err)
	}
}

func ProductRetry(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	if err := scope.RequireMasterData(ctx, true); err != nil {
		ctx.HTTPError(http.StatusForbidden)
		return
	}
	op, err := product.RetryInitialization(ctx, scope, ctx.PathParam("request"))
	if err == nil {
		ctx.Redirect(fmt.Sprintf("%s/products/%d", ctx.Data["BizRoot"], op.ProductID), http.StatusSeeOther)
	} else if errors.Is(err, product.ErrInitializationChanged) {
		ctx.HTTPError(http.StatusConflict, "Initialization changed; review the existing files and protection before retrying.")
	} else if op != nil && !errors.Is(err, access.ErrDenied) {
		ctx.HTTPError(http.StatusConflict, "Initialization is incomplete. Saved steps are retained; retry from the product catalog.")
	} else {
		productError(ctx, err)
	}
}

func renderProductInitialization(ctx *context.Context, form productInitializationForm, status int, errorKey string) {
	ctx.Data["Title"] = terminology.Text(ctx.Locale.Language(), "new_product")
	ctx.Data["Form"], ctx.Data["FormError"] = form, errorKey
	ctx.Data["PageIsBizProducts"] = true
	ctx.HTML(status, "biz/product_new")
}
