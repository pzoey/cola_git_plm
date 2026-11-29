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

func renderProductFields(ctx *context.Context, product *odm_model.Product, versionID int64, submitted map[int64]string) {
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
	values, err := odm_model.ListProductAttributeValues(ctx, product.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	fields, err := odm_service.EditableAttributeFields(ctx, product.CategoryID, "product", values, submitted)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"], ctx.Data["Product"] = "编辑主要信息", product
	ctx.Data["Categories"], ctx.Data["ProductAttributeFields"] = categories, fields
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

func renderVersionFields(ctx *context.Context, product *odm_model.Product, version *odm_model.ProductVersion, submitted map[int64]string) {
	values, err := odm_service.ListVersionAttributeValues(ctx, version.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	fields, err := odm_service.EditableAttributeFields(ctx, product.CategoryID, "version", values, submitted)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"], ctx.Data["Product"], ctx.Data["Version"] = "编辑版本信息", product, version
	ctx.Data["VersionAttributeFields"] = fields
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
	renderVersionFields(ctx, product, version, nil)
}

func ProductVersionUpdate(ctx *context.Context) {
	product, version := loadVersionForEdit(ctx)
	if version == nil {
		return
	}
	attributes, err := readWizardAttributes(ctx, "version_attributes")
	version.VersionName, version.Description = ctx.FormTrim("version_name"), ctx.FormTrim("description")
	if err == nil {
		_ = ctx.Req.ParseForm()
		err = odm_service.UpdateProductVersionInfoWithExt(ctx, ctx.Doer, product.ID, version.ID, version.VersionName, version.Description, attributes, ctx.Req.PostForm)
	}
	if err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		renderVersionFields(ctx, product, version, attributes)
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
	ctx.Data["ProductAttributeFields"] = []odm_service.WizardAttribute{}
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
	ctx.Data["VersionAttributeFields"] = []odm_service.WizardAttribute{}
	return true
}
