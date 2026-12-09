// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func productVersionContextAllowed(ctx *context.Context, productID, versionID int64) bool {
	if versionID <= 0 {
		return true
	}
	if err := odm_service.EnsureUserCanWriteProductVersion(ctx, ctx.Doer, productID, versionID); err != nil {
		ctx.NotFound()
		return false
	}
	return true
}

func renderProductFields(ctx *context.Context, product *odm_model.Product, versionID int64) {
	categories, _, err := odm_service.ListCategories(ctx, odm_model.CategoryListOptions{
		Status: "enabled", Page: 1, PageSize: 1000,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	found := false
	for _, category := range categories {
		found = found || category.ID == product.CategoryID
	}
	if !found {
		if category, err := odm_model.GetCategoryByID(ctx, product.CategoryID); err == nil {
			categories = append(categories, category)
		}
	}
	ctx.Data["Title"], ctx.Data["Product"] = "编辑主要信息", product
	ctx.Data["Categories"] = categories
	ctx.Data["ProductStatusLabel"] = odm_service.ProductStatusLabel(product.ProductStatus)
	ctx.Data["CurrentVersionID"] = versionID
	if !attachProductSchemaForm(ctx, product, product.CategoryID) {
		return
	}
	ctx.HTML(http.StatusOK, tplProductEdit)
}

func loadVersionForEdit(ctx *context.Context) (*odm_model.Product, *odm_model.ProductVersion) {
	detail := loadProductForWrite(ctx)
	if detail == nil {
		return nil, nil
	}
	versionID := ctx.PathParamInt64("version_id")
	if versionID <= 0 || !productVersionContextAllowed(ctx, detail.Product.ID, versionID) {
		return nil, nil
	}
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil || version.ProductID != detail.Product.ID {
		ctx.NotFound()
		return nil, nil
	}
	return detail.Product, version
}

func renderVersionFields(ctx *context.Context, product *odm_model.Product, version *odm_model.ProductVersion) {
	ctx.Data["Title"], ctx.Data["Product"], ctx.Data["Version"] = "编辑版本信息", product, version
	if !attachVersionSchemaForm(ctx, product, version) {
		return
	}
	ctx.HTML(http.StatusOK, templates.TplName("odm/product_version_edit"))
}

func ProductVersionEdit(ctx *context.Context) {
	product, version := loadVersionForEdit(ctx)
	if version == nil {
		return
	}
	renderVersionFields(ctx, product, version)
}

func ProductVersionUpdate(ctx *context.Context) {
	product, version := loadVersionForEdit(ctx)
	if version == nil {
		return
	}
	version.VersionName, version.Description = ctx.FormTrim("version_name"), ctx.FormTrim("description")
	_ = ctx.Req.ParseForm()
	if err := odm_service.UpdateProductVersionInfoWithExt(ctx, ctx.Doer, product.ID, version.ID, version.VersionName, version.Description, ctx.Req.PostForm); err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		renderVersionFields(ctx, product, version)
		return
	}
	ctx.Flash.Success("版本信息已更新")
	ctx.Redirect(fmt.Sprintf("%s/odm/products/%d?version_id=%d&tab=info", setting.AppSubURL, product.ID, version.ID))
}

func attachProductSchemaForm(ctx *context.Context, product *odm_model.Product, categoryID int64) bool {
	section, err := odm_service.ProductExtForm(ctx, product, categoryID, ctx.Req.PostForm, "")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	if section == nil {
		return true
	}
	ctx.Data["ProductUseSchema"] = true
	ctx.Data["ProductExtSection"] = section
	return true
}

func attachVersionSchemaForm(ctx *context.Context, product *odm_model.Product, version *odm_model.ProductVersion) bool {
	section, err := odm_service.VersionExtForm(ctx, product, version, 0, ctx.Req.PostForm, "")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	if section == nil {
		return true
	}
	ctx.Data["VersionUseSchema"] = true
	ctx.Data["VersionExtSection"] = section
	return true
}
