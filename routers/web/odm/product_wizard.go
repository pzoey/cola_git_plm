// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	access_model "gitea.dev/models/perm/access"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/models/unit"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

type productWizardForm struct {
	ProductName        string
	ProductCode        string
	CategoryID         int64
	Description        string
	VersionCode        string
	VersionName        string
	VersionDescription string
	SourceType         string
	ReleaseID          int64
	CommitSHA          string
	Attributes         map[int64]string
	VersionAttributes  map[int64]string
}

type productWizardRelease struct {
	ID             int64
	VersionCode    string
	ReleaseVersion string
	GitTag         string
	CommitSHA      string
	ReleasedDate   string
}

// ProductWizard is the common entry for all three independent business flows.
func ProductWizard(ctx *context.Context) {
	mode := ctx.FormString("mode")
	switch mode {
	case "":
		ctx.Data["Title"] = "产品创建与演进"
		ctx.Data["WizardMode"] = ""
		ctx.HTML(http.StatusOK, "odm/product_wizard")
	case "new":
		ProductNew(ctx)
	case "upgrade", "derive":
		if productID := ctx.FormInt64("product_id"); productID > 0 {
			renderProductEvolution(ctx, productID, mode, nil, http.StatusOK)
			return
		}
		wizardPage := listPageNum(ctx, "page")
		wizardSize := resolveListPageSize(ctx, "product_wizard")
		products, total, err := odm_service.ListProducts(ctx, ctx.Doer, ctx.FormTrim("q"), wizardPage, wizardSize, "alphabetically")
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		// Populate category names for the source product picker.
		for _, product := range products {
			category, err := odm_model.GetCategoryByID(ctx, product.CategoryID)
			if err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			product.CategoryName = category.Name
		}
		ctx.Data["Title"] = "产品创建与演进"
		ctx.Data["WizardMode"] = mode
		ctx.Data["Products"] = products
		ctx.Data["Keyword"] = ctx.FormTrim("q")
		publishListPager(ctx, "product_wizard", total, wizardPage, wizardSize)
		ctx.HTML(http.StatusOK, "odm/product_wizard")
	default:
		ctx.NotFound()
	}
}

// ProductVersionLegacyNew keeps the old product picker URL usable.
func ProductVersionLegacyNew(ctx *context.Context) {
	target := setting.AppSubURL + "/odm/products/new?mode=upgrade"
	if id := ctx.FormInt64("product_id"); id > 0 {
		target += fmt.Sprintf("&product_id=%d", id)
	}
	ctx.Redirect(target)
}

func readWizardAttributes(ctx *context.Context, prefix string) (map[int64]string, error) {
	result := make(map[int64]string)
	for key, values := range ctx.Req.PostForm {
		if !strings.HasPrefix(key, prefix+"[") {
			continue
		}
		if !strings.HasSuffix(key, "]") {
			return nil, fmt.Errorf("属性参数格式不正确")
		}
		id, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(key, prefix+"["), "]"), 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("属性参数不正确")
		}
		encoded, err := json.Marshal(values)
		if err != nil {
			return nil, err
		}
		result[id] = string(encoded)
	}
	return result, nil
}

func readProductWizardForm(ctx *context.Context) (*productWizardForm, error) {
	if err := ctx.Req.ParseForm(); err != nil {
		return nil, fmt.Errorf("读取产品表单失败: %w", err)
	}
	form := &productWizardForm{
		ProductName: ctx.FormString("product_name"), ProductCode: ctx.FormString("product_code"),
		CategoryID: ctx.FormInt64("category_id"), Description: ctx.FormString("description"),
		VersionCode: ctx.FormString("version_code"), VersionName: ctx.FormString("version_name"),
		VersionDescription: ctx.FormString("version_description"), SourceType: ctx.FormTrim("source_type"),
		ReleaseID: ctx.FormInt64("release_id"), CommitSHA: ctx.FormTrim("commit_sha"),
	}
	var err error
	form.Attributes, err = readWizardAttributes(ctx, "attributes")
	if err == nil {
		form.VersionAttributes, err = readWizardAttributes(ctx, "version_attributes")
	}
	return form, err
}

// ProductNew renders the existing product creation flow inside the wizard.
func ProductNew(ctx *context.Context) {
	renderProductNew(ctx, &productWizardForm{CategoryID: ctx.FormInt64("category_id")}, http.StatusOK)
}

func renderProductNew(ctx *context.Context, form *productWizardForm, status int) {
	categories, _, err := odm_service.ListCategories(ctx, odm_model.CategoryListOptions{
		Status: "enabled", Page: 1, PageSize: 1000,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "新建产品"
	ctx.Data["WizardMode"] = "new"
	ctx.Data["WizardTitle"] = "新建产品"
	ctx.Data["WizardDescription"] = "创建独立产品及工程资料，自动建立初始研发版本。"
	ctx.Data["WizardReturnURL"] = setting.AppSubURL + "/odm/products"
	ctx.Data["Categories"] = categories
	ctx.Data["Form"] = form
	validCategory := false
	for _, category := range categories {
		validCategory = validCategory || category.ID == form.CategoryID
	}
	if validCategory {
		productFields, err := odm_service.ProductWizardAttributes(ctx, form.CategoryID, "product", nil, form.Attributes)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		versionFields, err := odm_service.ProductWizardAttributes(ctx, form.CategoryID, "version", nil, form.VersionAttributes)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["ProductAttributes"] = productFields
		ctx.Data["VersionAttributes"] = versionFields
		if !attachWizardSchemaForms(ctx, form, nil, "new") {
			return
		}
	}
	ctx.HTML(status, tplProductCreate)
}

// ProductCreate retains the submitted form when validation fails.
func ProductCreate(ctx *context.Context) {
	form, err := readProductWizardForm(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + "/odm/products/new?mode=new")
		return
	}
	product, err := odm_service.CreateProduct(ctx, ctx.Doer, odm_service.ProductInput{
		ProductName: form.ProductName, ProductCode: form.ProductCode, CategoryID: form.CategoryID,
		Description: form.Description, VersionCode: form.VersionCode, VersionName: form.VersionName,
		VersionDescription: form.VersionDescription, Attributes: form.Attributes, VersionAttributes: form.VersionAttributes,
		ExtForm: formExt(ctx), VersionExtForm: formExt(ctx),
	})
	if product != nil {
		if err != nil {
			ctx.Flash.Error(err.Error())
		} else {
			ctx.Flash.Success("产品创建成功。")
		}
		ctx.Redirect(newProductDetailURL(ctx, product.ID, err == nil))
		return
	}
	ctx.Flash.Error(err.Error(), true)
	renderProductNew(ctx, form, http.StatusUnprocessableEntity)
}

func ProductVersionFromReleaseNew(ctx *context.Context) {
	renderProductEvolution(ctx, ctx.PathParamInt64("id"), "upgrade", nil, http.StatusOK)
}

func ProductDeriveNew(ctx *context.Context) {
	renderProductEvolution(ctx, ctx.PathParamInt64("id"), "derive", nil, http.StatusOK)
}

// renderProductEvolution always reloads baselines from the selected product.
// An explicit source version from the workspace is checked before it is used.
func renderProductEvolution(ctx *context.Context, productID int64, mode string, form *productWizardForm, status int) {
	product, err := odm_service.GetProduct(ctx, ctx.Doer, productID)
	if err != nil {
		ctx.NotFound()
		return
	}
	repo, err := repo_model.GetRepositoryByID(ctx, product.RepoID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	permission, err := access_model.GetIndividualUserRepoPermission(ctx, repo, ctx.Doer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if !permission.CanWrite(unit.TypeCode) || repo.IsArchived {
		ctx.NotFound()
		return
	}
	category, err := odm_model.GetCategoryByID(ctx, product.CategoryID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	product.CategoryName = category.Name
	versions, err := odm_service.ListReadableProductVersions(ctx, ctx.Doer, productID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	sourceVersionID := ctx.FormInt64("source_version_id")
	if sourceVersionID < 0 {
		ctx.NotFound()
		return
	}
	validVersion := sourceVersionID == 0
	releases := make([]productWizardRelease, 0)
	for _, version := range versions {
		if sourceVersionID > 0 && version.ID != sourceVersionID {
			continue
		}
		validVersion = true
		items, err := odm_service.ListProductReleases(ctx, version.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		for _, release := range items {
			if release.ReleaseStatus != odm_model.ProductReleaseReleased {
				continue
			}
			releases = append(releases, productWizardRelease{
				ID: release.ID, VersionCode: version.VersionCode,
				ReleaseVersion: release.ReleaseVersion, GitTag: release.GitTag,
				CommitSHA: release.CommitSHA, ReleasedDate: release.ReleasedAt.Format("2006-01-02"),
			})
		}
	}
	if !validVersion {
		ctx.NotFound()
		return
	}
	if form == nil {
		form = &productWizardForm{
			SourceType: ctx.FormTrim("source_type"),
			ReleaseID:  ctx.FormInt64("release_id"),
			CommitSHA:  ctx.FormTrim("commit_sha"),
		}
	}
	sourceType, err := odm_service.NormalizeProductVersionSourceType(form.SourceType)
	if err != nil {
		ctx.NotFound()
		return
	}
	form.SourceType = sourceType
	if mode == "derive" {
		sourceType = odm_service.ProductVersionSourceRelease
		form.SourceType = sourceType
	}

	var savedVersionValues []*odm_model.AttributeValue
	wizardReady := false
	if mode == "derive" {
		// Derive stays release-only. A release is selected explicitly and
		// preserved after a failed POST.
		if form.ReleaseID > 0 {
			source, err := odm_service.GetProductReleaseSource(ctx, productID, form.ReleaseID)
			if err != nil || (sourceVersionID > 0 && source.Version.ID != sourceVersionID) {
				if err == nil {
					err = fmt.Errorf("正式发布记录不属于所选研发版本")
				}
				ctx.Flash.Error(err.Error(), true)
				form.ReleaseID = 0
			} else {
				savedVersionValues, err = odm_service.ListVersionAttributeValues(ctx, source.Version.ID)
				if err != nil {
					ctx.ServerErrorAuto(err)
					return
				}
				wizardReady = true
				ctx.Data["SchemaSourceProduct"] = source.Product
				ctx.Data["SchemaSourceVersion"] = source.Version
			}
		}
	} else {
		switch sourceType {
		case odm_service.ProductVersionSourceRelease:
			wizardReady = form.ReleaseID > 0
		case odm_service.ProductVersionSourceBranch:
			wizardReady = sourceVersionID > 0 && validVersion
		case odm_service.ProductVersionSourceSHA:
			wizardReady = form.CommitSHA != ""
		}
		if wizardReady {
			source, err := odm_service.ResolveProductConfigSource(ctx, ctx.Doer, productID, sourceType, form.ReleaseID, sourceVersionID, form.CommitSHA)
			if err != nil {
				ctx.Flash.Error(err.Error(), true)
				wizardReady = false
			} else {
				savedVersionValues, err = odm_service.ListVersionAttributeValues(ctx, source.Version.ID)
				if err != nil {
					ctx.ServerErrorAuto(err)
					return
				}
				form.CommitSHA = source.CommitSHA
				ctx.Data["ResolvedSource"] = source
				ctx.Data["SchemaSourceProduct"] = source.Product
				ctx.Data["SchemaSourceVersion"] = source.Version
			}
		}
	}
	versionFields, err := odm_service.ProductWizardAttributes(ctx, product.CategoryID, "version", savedVersionValues, form.VersionAttributes)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if mode == "derive" {
		savedValues, err := odm_model.ListProductAttributeValues(ctx, productID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		fields, err := odm_service.ProductWizardAttributes(ctx, product.CategoryID, "product", savedValues, form.Attributes)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["ProductAttributes"] = fields
	}
	ctx.Data["Title"] = "升级现有产品"
	ctx.Data["WizardTitle"] = "升级现有产品"
	ctx.Data["WizardDescription"] = "以来源正式发布、已有配置分支或指定提交为基线，在原产品下创建新的并行配置版本。"
	if mode == "derive" {
		ctx.Data["Title"] = "派生新产品"
		ctx.Data["WizardTitle"] = "派生新产品"
		ctx.Data["WizardDescription"] = "以正式发布版本为基线，创建独立产品，并保留来源关系。"
	}
	ctx.Data["WizardMode"] = mode
	ctx.Data["WizardReturnURL"] = setting.AppSubURL + fmt.Sprintf("/odm/products/%d?version_id=%d", productID, sourceVersionID)
	ctx.Data["Product"] = product
	ctx.Data["Form"] = form
	ctx.Data["SourceType"] = sourceType
	ctx.Data["SourceVersionID"] = sourceVersionID
	ctx.Data["SourceVersions"] = versions
	ctx.Data["Releases"] = releases
	ctx.Data["VersionAttributes"] = versionFields
	ctx.Data["WizardReady"] = wizardReady
	if !attachWizardSchemaForms(ctx, form, product, mode) {
		return
	}
	if mode == "derive" {
		ctx.HTML(status, tplProductDerive)
	} else {
		ctx.HTML(status, tplProductVersionFromRelease)
	}
}

func ProductVersionFromReleaseCreate(ctx *context.Context) {
	form, err := readProductWizardForm(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + fmt.Sprintf("/odm/products/%d/versions/new", ctx.PathParamInt64("id")) + upgradeSourceQuery(ctx))
		return
	}
	// Accept older upgrade forms which used description for the version note.
	if form.VersionDescription == "" {
		form.VersionDescription = ctx.FormString("description")
	}
	version, err := odm_service.CreateProductVersionFromRelease(ctx, ctx.Doer, odm_service.ProductVersionFromReleaseInput{
		ProductID: ctx.PathParamInt64("id"), SourceType: form.SourceType, ReleaseID: form.ReleaseID,
		CommitSHA: form.CommitSHA, SourceVersionID: ctx.FormInt64("source_version_id"),
		VersionCode: form.VersionCode, VersionName: form.VersionName,
		Description: form.VersionDescription, Attributes: form.VersionAttributes,
		ExtForm: formExt(ctx),
	})
	if version != nil {
		if err != nil {
			ctx.Flash.Error(err.Error())
		} else {
			ctx.Flash.Success("配置版本创建成功。")
		}
		ctx.Redirect(setting.AppSubURL + fmt.Sprintf("/odm/products/%d?version_id=%d", version.ProductID, version.ID))
		return
	}
	if odm_service.IsErrProductNotExist(err) {
		ctx.NotFound()
		return
	}
	ctx.Flash.Error(err.Error(), true)
	renderProductEvolution(ctx, ctx.PathParamInt64("id"), "upgrade", form, http.StatusUnprocessableEntity)
}

func ProductDeriveCreate(ctx *context.Context) {
	form, err := readProductWizardForm(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(setting.AppSubURL + fmt.Sprintf("/odm/products/%d/derive", ctx.PathParamInt64("id")))
		return
	}
	product, err := odm_service.DeriveProductFromRelease(ctx, ctx.Doer, odm_service.DeriveProductInput{
		SourceProductID: ctx.PathParamInt64("id"), SourceReleaseID: form.ReleaseID,
		SourceVersionID: ctx.FormInt64("source_version_id"), ProductCode: form.ProductCode,
		ProductName: form.ProductName, Description: form.Description, VersionCode: form.VersionCode,
		VersionName: form.VersionName, VersionDescription: form.VersionDescription,
		Attributes: form.Attributes, VersionAttributes: form.VersionAttributes,
		ExtForm: formExt(ctx), VersionExtForm: formExt(ctx),
	})
	if product != nil {
		if err != nil {
			ctx.Flash.Error(err.Error())
		} else {
			ctx.Flash.Success("新产品派生成功。")
		}
		ctx.Redirect(newProductDetailURL(ctx, product.ID, err == nil))
		return
	}
	if odm_service.IsErrProductNotExist(err) {
		ctx.NotFound()
		return
	}
	ctx.Flash.Error(err.Error(), true)
	renderProductEvolution(ctx, ctx.PathParamInt64("id"), "derive", form, http.StatusUnprocessableEntity)
}

// upgradeSourceQuery keeps the source selection that the upgrade wizard GET
// already reads, so a rejected POST returns to the same baseline.
func upgradeSourceQuery(ctx *context.Context) string {
	query := url.Values{}
	if sourceType := ctx.FormTrim("source_type"); sourceType != "" {
		query.Set("source_type", sourceType)
	}
	if sourceVersionID := ctx.FormInt64("source_version_id"); sourceVersionID > 0 {
		query.Set("source_version_id", strconv.FormatInt(sourceVersionID, 10))
	}
	if releaseID := ctx.FormInt64("release_id"); releaseID > 0 {
		query.Set("release_id", strconv.FormatInt(releaseID, 10))
	}
	if commitSHA := ctx.FormTrim("commit_sha"); commitSHA != "" {
		query.Set("commit_sha", commitSHA)
	}
	if len(query) == 0 {
		return ""
	}
	return "?" + query.Encode()
}

// newProductDetailURL opens a newly created or derived product on its only
// initial version. Any lookup problem falls back to the default version.
func newProductDetailURL(ctx *context.Context, productID int64, created bool) string {
	productURL := setting.AppSubURL + fmt.Sprintf("/odm/products/%d", productID)
	if !created {
		return productURL
	}
	versions, err := odm_model.ListProductVersions(ctx, productID)
	if err != nil || len(versions) != 1 || versions[0] == nil || versions[0].ID <= 0 {
		return productURL
	}
	return productURL + fmt.Sprintf("?version_id=%d", versions[0].ID)
}

func formExt(ctx *context.Context) url.Values {
	if ctx == nil || ctx.Req == nil {
		return nil
	}
	return ctx.Req.PostForm
}

func attachWizardSchemaForms(ctx *context.Context, form *productWizardForm, product *odm_model.Product, mode string) bool {
	var sourceProduct *odm_model.Product
	var sourceVersion *odm_model.ProductVersion
	if value, ok := ctx.Data["SchemaSourceProduct"].(*odm_model.Product); ok {
		sourceProduct = value
	}
	if value, ok := ctx.Data["SchemaSourceVersion"].(*odm_model.ProductVersion); ok {
		sourceVersion = value
	}
	inheritedProduct, inheritedVersion := "", ""
	if sourceProduct != nil && sourceProduct.SchemaVersion > 0 {
		inheritedProduct = sourceProduct.ExtJSON
	}
	if sourceVersion != nil && sourceVersion.SchemaVersion > 0 {
		inheritedVersion = sourceVersion.ExtJSON
	}
	categoryID := int64(0)
	if form != nil {
		categoryID = form.CategoryID
	}
	if categoryID <= 0 && product != nil {
		categoryID = product.CategoryID
	}
	posted := ctx.Req.PostForm
	if mode == "new" || mode == "derive" {
		section, err := odm_service.ProductExtForm(ctx, nil, categoryID, posted, inheritedProduct)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return false
		}
		if section != nil {
			ctx.Data["ProductUseSchema"] = true
			ctx.Data["ProductExtSection"] = section
			ctx.Data["ProductAttributes"] = []odm_service.WizardAttribute{}
		}
	}
	section, err := odm_service.VersionExtForm(ctx, product, nil, categoryID, posted, inheritedVersion)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	if section != nil {
		ctx.Data["VersionUseSchema"] = true
		ctx.Data["VersionExtSection"] = section
		ctx.Data["VersionAttributes"] = []odm_service.WizardAttribute{}
	}
	return true
}
