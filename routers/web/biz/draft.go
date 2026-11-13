// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package biz

import (
	"errors"
	"fmt"
	"net/http"

	"gitea.dev/models/perm"
	"gitea.dev/models/unit"
	"gitea.dev/modules/biz/terminology"
	composition_service "gitea.dev/services/biz/composition"
	"gitea.dev/services/biz/draft"
	"gitea.dev/services/biz/product"
	"gitea.dev/services/context"

	"github.com/google/uuid"
)

func DraftNew(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	p, repo, err := product.Get(ctx, scope, ctx.PathParamInt64("id"))
	if err != nil {
		productError(ctx, err)
		return
	}
	if _, err := scope.RequireRepository(ctx, repo.ID, unit.TypeCode, perm.AccessModeWrite); err != nil {
		accessError(ctx, err)
		return
	}
	base, request, title := ctx.FormTrim("base"), uuid.NewString(), ""
	if retry := ctx.FormTrim("retry"); retry != "" {
		items, err := draft.List(ctx, scope, p.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		found := false
		for _, d := range items {
			if d.RequestID == retry {
				base, request, title = d.BaseSHA, d.RequestID, d.Title
				found = true
				break
			}
		}
		if !found {
			ctx.HTTPError(http.StatusNotFound)
			return
		}
	}
	snapshot, err := composition_service.Read(ctx, scope, p.ID, base)
	if err != nil {
		compositionError(ctx, err)
		return
	}
	ctx.Data["Title"] = terminology.Text(ctx.Locale.Language(), "new_draft")
	ctx.Data["Product"], ctx.Data["BaseSHA"], ctx.Data["RequestID"], ctx.Data["DraftTitle"] = p, snapshot.SHA, request, title
	ctx.Data["PageIsBizProducts"] = true
	ctx.HTML(http.StatusOK, "biz/draft_new")
}

func DraftCreate(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	productID := ctx.PathParamInt64("id")
	d, err := draft.Create(ctx, scope, productID, ctx.FormTrim("title"), ctx.FormTrim("base_sha"), ctx.FormTrim("request_id"))
	if err == nil {
		ctx.Redirect(fmt.Sprintf("%s/products/%d/composition?draft=%d", ctx.Data["BizRoot"], productID, d.ID), http.StatusSeeOther)
		return
	}
	if errors.Is(err, draft.ErrInvalid) || errors.Is(err, draft.ErrConflict) || d != nil {
		p, _, err := product.Get(ctx, scope, productID)
		if err != nil {
			productError(ctx, err)
			return
		}
		ctx.Data["Title"] = terminology.Text(ctx.Locale.Language(), "new_draft")
		ctx.Data["Product"], ctx.Data["BaseSHA"], ctx.Data["RequestID"], ctx.Data["DraftTitle"] = p, ctx.FormTrim("base_sha"), ctx.FormTrim("request_id"), ctx.FormTrim("title")
		ctx.Data["FormError"], ctx.Data["PageIsBizProducts"] = "draft_conflict", true
		ctx.HTML(http.StatusConflict, "biz/draft_new")
		return
	}
	compositionError(ctx, err)
}
