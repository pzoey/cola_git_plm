// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	copyProductFieldPrefix = "copy_product_schema_"
	copySchemeFieldPrefix  = "copy_scheme_schema_"
)

type productCopySettings struct {
	Selection odm_service.ProductCopySelection
	Baseline  string
	Options   odm_service.ProductCopyOptions
}

func readProductCopySettings(ctx *context.Context, productID int64) (productCopySettings, error) {
	settings := productCopySettings{
		Selection: odm_service.ProductCopySelection{ProductID: productID, SchemeID: ctx.FormInt64("source_version_id")},
		Baseline:  ctx.FormTrim("copy_source"),
		Options: odm_service.ProductCopyOptions{
			ProductFields: ctx.FormString("copy_product_fields") == "1",
			SchemeFields:  ctx.FormString("copy_scheme_fields") == "1",
			BOM:           ctx.FormString("copy_bom") == "1",
			Estimates:     ctx.FormString("copy_estimates") == "1",
		},
	}
	if settings.Baseline == "" || settings.Baseline == "current" {
		settings.Baseline = "current"
		return settings, nil
	}
	kind, raw, ok := strings.Cut(settings.Baseline, ":")
	id, err := strconv.ParseInt(raw, 10, 64)
	if !ok || err != nil || id <= 0 {
		return settings, odm_service.ErrProductNotExist
	}
	switch kind {
	case "snapshot":
		settings.Selection.SnapshotID = id
	case "release":
		settings.Selection.ReleaseID = id
	default:
		return settings, odm_service.ErrProductNotExist
	}
	settings.Baseline = kind + ":" + strconv.FormatInt(id, 10)
	return settings, nil
}

func productCopyURL(productID int64) string {
	return fmt.Sprintf("%s/odm/products/%d/copy", setting.AppSubURL, productID)
}

func productCopySettingsURL(settings productCopySettings, categoryID int64) string {
	q := url.Values{
		"source_version_id": {strconv.FormatInt(settings.Selection.SchemeID, 10)},
		"copy_source":       {settings.Baseline},
		"category_id":       {strconv.FormatInt(categoryID, 10)},
	}
	for key, picked := range map[string]bool{
		"copy_product_fields": settings.Options.ProductFields, "copy_scheme_fields": settings.Options.SchemeFields,
		"copy_bom": settings.Options.BOM, "copy_estimates": settings.Options.Estimates,
	} {
		if picked {
			q.Set(key, "1")
		}
	}
	return productCopyURL(settings.Selection.ProductID) + "?" + q.Encode()
}

func ProductCopyNew(ctx *context.Context) {
	renderProductCopy(ctx, ctx.PathParamInt64("id"))
}

// ProductCopyLegacy only redirects old bookmarks/forms. It must not perform
// the former implicit engineering fork or infer the user's copy choices.
func ProductCopyLegacy(ctx *context.Context) {
	q := url.Values{}
	if id := ctx.FormInt64("source_version_id"); id > 0 {
		q.Set("source_version_id", strconv.FormatInt(id, 10))
		if releaseID := ctx.FormInt64("release_id"); releaseID > 0 {
			q.Set("copy_source", fmt.Sprintf("release:%d", releaseID))
		}
	}
	target := productCopyURL(ctx.PathParamInt64("id"))
	if len(q) > 0 {
		target += "?" + q.Encode()
	}
	ctx.Redirect(target, http.StatusSeeOther)
}

func renderProductCopy(ctx *context.Context, productID int64) {
	settings, err := readProductCopySettings(ctx, productID)
	if err != nil {
		ctx.NotFound()
		return
	}
	form, err := readProductWizardForm(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if ctx.FormString("preview") == "1" && settings.Selection.SchemeID > 0 {
		if err := settings.Options.Validate(); err == nil && form.CategoryID > 0 {
			renderProductCopyReview(ctx, settings, form, http.StatusOK, false)
			return
		} else if err != nil {
			ctx.Flash.Error(err.Error(), true)
		} else {
			ctx.Flash.Error("请选择新产品的分类", true)
		}
	}

	product, err := odm_service.GetProduct(ctx, ctx.Doer, productID)
	if err != nil {
		ctx.NotFound()
		return
	}
	schemes, err := odm_service.ListReadableProductVersions(ctx, ctx.Doer, productID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	categories, _, err := odm_service.ListCategories(ctx, odm_model.CategoryListOptions{
		Status: "enabled", Page: 1, PageSize: 1000,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if form.CategoryID <= 0 {
		form.CategoryID = product.CategoryID
	}
	ctx.Data["Title"] = "复制产品"
	ctx.Data["WizardTitle"] = "复制产品"
	ctx.Data["WizardMode"] = "copy"
	ctx.Data["WizardDescription"] = "选择来源和要复制的内容。复制会创建一款独立产品，原产品不变。"
	ctx.Data["Product"] = product
	ctx.Data["CopyURL"] = productCopyURL(productID)
	ctx.Data["CopySettings"] = settings
	ctx.Data["CopySchemes"] = schemes
	ctx.Data["Categories"] = categories
	ctx.Data["Form"] = form
	if settings.Selection.SchemeID > 0 {
		source, err := odm_service.GetProductCopySource(ctx, ctx.Doer, settings.Selection, false)
		if err != nil {
			renderCopySourceError(ctx, err)
			return
		}
		ctx.Data["CopySource"] = source
		total, err := odm_service.CountSchemeSnapshots(ctx, ctx.Doer, source.Scheme.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		if total > 0 {
			size := resolveListPageSize(ctx, "product_wizard")
			pager := newListPager(ctx, "product_wizard", "snapshot_page", total, listPageNum(ctx, "snapshot_page"), size)
			items, err := odm_service.ListSchemeSnapshots(ctx, ctx.Doer, source.Scheme.ID, pager.Size, (pager.Current-1)*pager.Size)
			if err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			ctx.Data["CopySnapshots"] = items
			ctx.Data["CopySnapshotPager"] = pager
		}
		items, err := odm_service.ListReadableProductReleases(ctx, ctx.Doer, source.Scheme.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		releases := make([]*odm_model.ProductRelease, 0, len(items))
		for _, item := range items {
			if item.ReleaseStatus == odm_model.ProductReleaseReleased {
				releases = append(releases, item)
			}
		}
		ctx.Data["CopyReleases"] = releases
	}
	ctx.HTML(http.StatusOK, "odm/product_copy_choose")
}

func renderCopySourceError(ctx *context.Context, err error) {
	if odm_service.IsErrProductNotExist(err) {
		ctx.NotFound()
		return
	}
	ctx.ServerErrorAuto(err)
}

func renderProductCopyReview(ctx *context.Context, settings productCopySettings, form *productWizardForm, status int, posted bool) {
	form.LeadID = 0
	source, err := odm_service.GetProductCopySource(ctx, ctx.Doer, settings.Selection, settings.Options.BOM)
	if err != nil {
		renderCopySourceError(ctx, err)
		return
	}
	category, err := odm_model.GetCategoryByID(ctx, form.CategoryID)
	if err != nil || category.Status != "enabled" {
		ctx.Flash.Error("请选择可用的产品分类")
		ctx.Redirect(productCopySettingsURL(settings, 0))
		return
	}
	productExt, schemeExt := "", ""
	if settings.Options.ProductFields && !posted {
		productExt = source.Product.ExtJSON
		form.Description = source.Product.Description
	}
	if settings.Options.SchemeFields && !posted {
		schemeExt = source.SchemeExt
		form.VersionName, form.VersionDescription = source.SchemeName, source.SchemeNote
	}

	// Product and scheme can use identically named keys in their separate
	// schemas. Keep their HTTP field names distinct on the combined form.
	var productFields, schemeFields url.Values
	if posted {
		productFields = copySchemaPost(ctx.Req.PostForm, copyProductFieldPrefix)
		schemeFields = copySchemaPost(ctx.Req.PostForm, copySchemeFieldPrefix)
	}
	productSection, err := odm_service.ProductExtForm(ctx, nil, category.ID, productFields, productExt)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	schemeSection, err := odm_service.VersionExtForm(ctx, nil, nil, category.ID, schemeFields, schemeExt)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	prefixCopySchemaSection(productSection, copyProductFieldPrefix)
	prefixCopySchemaSection(schemeSection, copySchemeFieldPrefix)
	ctx.Data["Title"], ctx.Data["WizardTitle"], ctx.Data["WizardMode"] = "复制产品", "复制产品", "copy"
	ctx.Data["WizardDescription"] = "核对复制内容，为新产品和初始方案填写编号。"
	ctx.Data["WizardReturnURL"] = productCopySettingsURL(settings, form.CategoryID)
	ctx.Data["CopyMode"], ctx.Data["CopyURL"], ctx.Data["CopySettings"] = true, productCopyURL(source.Product.ID), settings
	ctx.Data["CopySource"], ctx.Data["CopyCategoryName"] = source, category.Name
	ctx.Data["Form"] = form
	ctx.Data["ProductUseSchema"], ctx.Data["ProductExtSection"] = productSection != nil, productSection
	ctx.Data["VersionUseSchema"], ctx.Data["VersionExtSection"] = schemeSection != nil, schemeSection
	ctx.HTML(status, tplProductCreate)
}

func copySchemaPost(form url.Values, prefix string) url.Values {
	values := make(url.Values)
	for key, raw := range form {
		if name, ok := strings.CutPrefix(key, prefix); ok {
			values[name] = raw
		}
	}
	return values
}

func prefixCopySchemaSection(section *odm_service.CatalogExtFormSection, prefix string) {
	if section == nil {
		return
	}
	for i, field := range section.Fields {
		copy := *field
		copy.Name, copy.ID = prefix+copy.Name, prefix+copy.ID
		section.Fields[i] = &copy
	}
}

func ProductCopyCreate(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	settings, err := readProductCopySettings(ctx, productID)
	if err != nil || settings.Selection.SchemeID <= 0 {
		ctx.NotFound()
		return
	}
	form, err := readProductWizardForm(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if err := settings.Options.Validate(); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(productCopySettingsURL(settings, form.CategoryID))
		return
	}
	product, err := odm_service.CopyProduct(ctx, ctx.Doer, odm_service.ProductInput{
		ProductName: form.ProductName, ProductCode: form.ProductCode, CategoryID: form.CategoryID, Description: form.Description,
		VersionCode: form.VersionCode, VersionName: form.VersionName, VersionDescription: form.VersionDescription,
		ExtForm: copySchemaPost(formExt(ctx), copyProductFieldPrefix), VersionExtForm: copySchemaPost(formExt(ctx), copySchemeFieldPrefix),
	}, settings.Selection, settings.Options)
	if err != nil {
		if odm_service.IsErrProductNotExist(err) {
			ctx.NotFound()
			return
		}
		ctx.Flash.Error(err.Error(), true)
		renderProductCopyReview(ctx, settings, form, http.StatusUnprocessableEntity, true)
		return
	}
	ctx.Flash.Success("产品已复制，原产品不变")
	ctx.Redirect(newProductDetailURL(ctx, product.ID, true))
}
