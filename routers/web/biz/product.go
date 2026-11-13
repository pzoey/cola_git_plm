// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package biz

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	"gitea.dev/models/organization"
	access_model "gitea.dev/models/perm/access"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unit"
	"gitea.dev/modules/biz/terminology"
	"gitea.dev/services/biz/access"
	"gitea.dev/services/biz/draft"
	"gitea.dev/services/biz/product"
	"gitea.dev/services/context"

	"github.com/google/uuid"
)

type productForm struct {
	product.Fields
	ID      int64
	RepoID  int64
	Code    string
	Version int64
}

type productView struct {
	*biz.Product
	Repository     *repo_model.Repository
	Release        *repo_model.Release
	CanReadIssues  bool
	CanReadPulls   bool
	CanReadCode    bool
	CanWrite       bool
	CanCreateDraft bool
}

func productData(ctx *context.Context, p *biz.Product, repo *repo_model.Repository) (*productView, error) {
	permission, err := access_model.GetDoerRepoPermission(ctx, repo, ctx.Doer)
	if err != nil {
		return nil, err
	}
	v := &productView{Product: p, Repository: repo, CanReadCode: permission.CanRead(unit.TypeCode), CanReadIssues: permission.CanRead(unit.TypeIssues), CanReadPulls: permission.CanRead(unit.TypePullRequests)}
	if permission.CanRead(unit.TypeReleases) {
		v.Release, err = repo_model.GetLatestRelease(ctx, repo)
		if repo_model.IsErrReleaseNotExist(err) {
			err = nil
		}
	}
	return v, err
}

func Products(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	page, query, view := max(1, ctx.FormInt("page")), ctx.FormTrim("q"), ctx.FormTrim("view")
	if view != "table" {
		view = "cards"
	}
	options := product.ListOptions{ListOptions: db.ListOptions{Page: page, PageSize: 24}, Query: query}
	items, count, err := product.List(ctx, scope, options)
	if err != nil {
		accessError(ctx, err)
		return
	}
	views := make([]*productView, 0, len(items))
	for _, p := range items {
		repo, err := repo_model.GetRepositoryByID(ctx, p.RepoID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		v, err := productData(ctx, p, repo)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		views = append(views, v)
	}
	canWrite := scope.RequireMasterData(ctx, true)
	if canWrite != nil && !errors.Is(canWrite, access.ErrDenied) {
		ctx.ServerErrorAuto(canWrite)
		return
	}
	ctx.Data["Title"] = terminology.Text(ctx.Locale.Language(), "products")
	ctx.Data["PageIsBizProducts"] = true
	ctx.Data["Products"], ctx.Data["Count"] = views, count
	ctx.Data["CanWriteProducts"] = canWrite == nil
	if canWrite == nil {
		pending, err := product.PendingInitializations(ctx, scope)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["PendingInitializations"] = pending
	}
	ctx.Data["Query"], ctx.Data["View"] = query, view
	values := url.Values{"q": {query}, "view": {view}}
	if page > 1 {
		values.Set("page", strconv.Itoa(page-1))
		ctx.Data["PreviousPage"] = "?" + values.Encode()
	}
	if int64(page)*24 < count {
		values.Set("page", strconv.Itoa(page+1))
		ctx.Data["NextPage"] = "?" + values.Encode()
	}
	values.Del("page")
	values.Set("view", "cards")
	ctx.Data["CardsURL"] = "?" + values.Encode()
	values.Set("view", "table")
	ctx.Data["TableURL"] = "?" + values.Encode()
	ctx.HTML(http.StatusOK, "biz/products")
}

func Product(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	p, repo, err := product.Get(ctx, scope, ctx.PathParamInt64("id"))
	if err != nil {
		productError(ctx, err)
		return
	}
	v, err := productData(ctx, p, repo)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	writeErr := scope.RequireMasterData(ctx, true)
	if writeErr != nil && !errors.Is(writeErr, access.ErrDenied) {
		ctx.ServerErrorAuto(writeErr)
		return
	}
	permission, err := access_model.GetDoerRepoPermission(ctx, repo, ctx.Doer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	v.CanWrite = writeErr == nil && permission.CanWrite(unit.TypeCode)
	v.CanCreateDraft = permission.CanWrite(unit.TypeCode)
	drafts, err := draft.List(ctx, scope, p.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Drafts"] = drafts
	ctx.Data["Title"], ctx.Data["Product"], ctx.Data["PageIsBizProducts"] = p.Name, v, true
	ctx.HTML(http.StatusOK, "biz/product")
}

func ProductRegister(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	if err := scope.RequireMasterData(ctx, true); err != nil {
		ctx.HTTPError(http.StatusForbidden)
		return
	}
	renderProductForm(ctx, scope, productForm{Fields: product.Fields{OwnerID: ctx.Doer.ID}}, http.StatusOK, "")
}

func ProductEdit(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	if err := scope.RequireMasterData(ctx, true); err != nil {
		ctx.HTTPError(http.StatusForbidden)
		return
	}
	p, repo, err := product.Get(ctx, scope, ctx.PathParamInt64("id"))
	if err != nil {
		productError(ctx, err)
		return
	}
	permission, err := access_model.GetDoerRepoPermission(ctx, repo, ctx.Doer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if !permission.CanWrite(unit.TypeCode) {
		ctx.HTTPError(http.StatusForbidden)
		return
	}
	renderProductForm(ctx, scope, productForm{ID: p.ID, RepoID: p.RepoID, Code: p.Code, Version: p.Version, Fields: product.Fields{Name: p.Name, Category: p.Category, OwnerID: p.OwnerID}}, http.StatusOK, "")
}

func ProductSave(ctx *context.Context) {
	scope := prepare(ctx)
	if scope == nil {
		return
	}
	if err := scope.RequireMasterData(ctx, true); err != nil {
		ctx.HTTPError(http.StatusForbidden)
		return
	}
	form := productForm{ID: ctx.PathParamInt64("id"), RepoID: ctx.FormInt64("repo_id"), Code: ctx.FormTrim("code"), Version: ctx.FormInt64("version"), Fields: product.Fields{Name: ctx.FormTrim("name"), Category: ctx.FormTrim("category"), OwnerID: ctx.FormInt64("owner_id")}}
	var err error
	if ctx.PathParam("id") == "" {
		var p *biz.Product
		p, err = product.Register(ctx, scope, form.RepoID, form.Code, form.Fields, uuid.NewString())
		if err == nil {
			form.ID = p.ID
		}
	} else {
		err = product.Update(ctx, scope, form.ID, form.Version, form.Fields, uuid.NewString())
	}
	if err == nil {
		ctx.Redirect(fmt.Sprintf("%s/products/%d", ctx.Data["BizRoot"], form.ID), http.StatusSeeOther)
		return
	}
	switch {
	case errors.Is(err, product.ErrInvalid):
		renderProductForm(ctx, scope, form, http.StatusUnprocessableEntity, "invalid")
	case errors.Is(err, product.ErrDuplicate):
		renderProductForm(ctx, scope, form, http.StatusConflict, "duplicate_product")
	case errors.Is(err, product.ErrConflict):
		renderProductForm(ctx, scope, form, http.StatusConflict, "conflict")
	default:
		productError(ctx, err)
	}
}

func renderProductForm(ctx *context.Context, scope *access.Context, form productForm, status int, errorKey string) {
	key := "register_product"
	if form.ID == 0 {
		repos, err := product.Candidates(ctx, scope)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["Repositories"] = repos
	} else {
		key = "edit_product"
	}
	org, err := organization.GetOrgByID(ctx, scope.OrganizationID())
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	members, _, err := org.GetMembers(ctx, ctx.Doer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = terminology.Text(ctx.Locale.Language(), key)
	ctx.Data["Form"], ctx.Data["FormError"], ctx.Data["Members"] = form, errorKey, members
	ctx.Data["PageIsBizProducts"] = true
	ctx.HTML(status, "biz/product_form")
}

func productError(ctx *context.Context, err error) {
	if errors.Is(err, product.ErrNotFound) {
		ctx.HTTPError(http.StatusNotFound)
	} else {
		accessError(ctx, err)
	}
}
