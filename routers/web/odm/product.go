// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	access_model "gitea.dev/models/perm/access"
	unit_model "gitea.dev/models/unit"
	"gitea.dev/modules/git"
	"gitea.dev/modules/httplib"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/modules/typesniffer"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplProductCreate             templates.TplName = "odm/product_create"
	tplProductVersionFromRelease templates.TplName = "odm/product_version_from_release"
	tplProductEdit               templates.TplName = "odm/product_edit"
)

type ProductFileItem struct {
	Name             string
	Path             string
	URL              string
	Size             int64
	IsDir            bool
	PendingOperation string
}

// ProductDetail renders the product engineering workspace.
func ProductDetail(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	if productID <= 0 {
		ctx.NotFound()
		return
	}

	detail, err := odm_service.GetProductBusinessDetail(ctx, ctx.Doer, productID)
	if err != nil {
		if odm_service.IsErrProductNotExist(err) {
			ctx.NotFound()
			return
		}
		ctx.ServerErrorAuto(err)
		return
	}

	// An explicitly requested version must be in the caller's scoped scheme list.
	requestedVersionID := ctx.FormInt64("version_id")
	if requestedVersionID > 0 {
		found := false
		for i := range detail.Versions {
			if detail.Versions[i].ID == requestedVersionID {
				found = true
				break
			}
		}
		if !found {
			ctx.NotFound()
			return
		}
	}

	// Business data permission does not depend on Git. Native access is a
	// second gate for file operations only, even while a new grant syncs.
	var defaultBranch string
	var canReadCode, canWriteCode bool
	if detail.Repository != nil {
		defaultBranch = detail.Repository.DefaultBranch
		permission, err := access_model.GetIndividualUserRepoPermission(ctx, detail.Repository, ctx.Doer)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		canReadCode = permission.CanRead(unit_model.TypeCode)
		canWriteCode = permission.CanWrite(unit_model.TypeCode)
	}
	currentVersion := selectCurrentProductVersion(detail.Versions, requestedVersionID, defaultBranch)
	requestedTab := ctx.FormString("tab")
	activeTab := productDetailTab(requestedTab)

	ctx.Data["Title"] = detail.Product.ProductName
	ctx.Data["Product"] = detail.Product
	ctx.Data["CreatorName"] = detail.CreatorName
	ctx.Data["ProductStatusLabel"] = odm_service.ProductStatusLabel(detail.Product.ProductStatus)
	ctx.Data["ProductExtView"] = odm_service.ProductExtForDisplay(ctx, detail.Product)
	ctx.Data["RelatedProducts"] = detail.RelatedProducts
	ctx.Data["CurrentVersion"] = currentVersion
	refs := []odm_service.TaskExecutionRef{{Object: "product", ID: productID}}
	if currentVersion != nil {
		refs = append(refs, odm_service.TaskExecutionRef{Object: "product_version", ID: currentVersion.ID})
	}
	assignBusinessExecutionTasks(ctx, refs...)
	ctx.Data["CurrentVersionID"] = int64(0)
	ctx.Data["ActiveTab"] = activeTab
	ctx.Data["CanWriteCode"] = canWriteCode
	ctx.Data["CanReadCode"] = canReadCode
	ctx.Data["ProductCanStartDevelopment"] = detail.Product.ProductStatus == odm_model.ProductStatusPlanning && !detail.Product.HasRepository()
	ctx.Data["EngineeringBranchReady"] = detail.Repository != nil && currentVersion != nil && currentVersion.BranchExists

	var detailPager *ListPager
	page, pageSize := listPageNum(ctx, "page"), resolveListPageSize(ctx, "product_detail")
	switch activeTab {
	case "leads":
		items, total, err := odm_service.ListLeadsForUser(ctx, ctx.Doer, odm_model.LeadListOptions{
			ProductID: productID, Page: page, PageSize: pageSize,
		})
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["ProductLeads"] = odm_service.DecorateLeads(ctx, ctx.Doer, items)
		detailPager = publishListPager(ctx, "product_detail", total, page, pageSize)
	case "orders":
		items, total, err := odm_service.ListProductOrderItems(ctx, ctx.Doer, productID, page, pageSize)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["ProductOrders"] = items
		detailPager = publishListPager(ctx, "product_detail", total, page, pageSize)
	}

	if currentVersion != nil {
		ctx.Data["CurrentVersionID"] = currentVersion.ID
		otherPlans := make([]odm_service.ProductVersionDisplay, 0, len(detail.Versions)-1)
		for _, plan := range detail.Versions {
			if plan.ID != currentVersion.ID {
				otherPlans = append(otherPlans, plan)
			}
		}
		ctx.Data["OtherPlans"] = otherPlans

		canUsePlanTeam, err := odm_service.CanUserReadProductVersion(ctx, ctx.Doer, currentVersion.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["CanWriteVersion"] = canUsePlanTeam
		if activeTab == "info" {
			ctx.Data["SchemeCanConfirm"] = canUsePlanTeam && !currentVersion.HasBranch() &&
				(currentVersion.VersionStatus == odm_model.ProductVersionStatusDraft || currentVersion.VersionStatus == odm_model.ProductVersionStatusDiscussing)
			if canUsePlanTeam && !currentVersion.HasBranch() && currentVersion.VersionStatus == odm_model.ProductVersionStatusConfirmed {
				canStart := detail.Product.ProductStatus == odm_model.ProductStatusDevelopment && detail.Repository != nil && canWriteCode
				ctx.Data["SchemeCanStartDevelopment"] = canStart
				if canStart && currentVersion.PendingBranchBaseSHA == "" && currentVersion.SourceCommitSHA == "" {
					requiresSource, err := odm_service.ProductHasEngineeringScheme(ctx, productID)
					if err != nil {
						ctx.ServerErrorAuto(err)
						return
					}
					ctx.Data["EngineeringRequiresSource"] = requiresSource
					if requiresSource {
						sources := make([]odm_service.ProductVersionDisplay, 0)
						for _, option := range otherPlans {
							if option.BranchExists {
								sources = append(sources, option)
							}
						}
						ctx.Data["EngineeringSourcePlans"] = sources
					}
				}
			}
			ctx.Data["VersionExtView"] = odm_service.VersionExtForDisplay(ctx, detail.Product, &currentVersion.ProductVersion)
			if detail.Product.SourceProductID > 0 && detail.Product.SourceSchemeID > 0 {
				origin, err := odm_service.GetProductCopySource(ctx, ctx.Doer, odm_service.ProductCopySelection{
					ProductID: detail.Product.SourceProductID, SchemeID: detail.Product.SourceSchemeID,
					SnapshotID: detail.Product.SourceSchemeSnapshotID, ReleaseID: detail.Product.SourceReleaseID,
				}, false)
				if err == nil {
					ctx.Data["ProductCopyOrigin"] = origin
				} else if !odm_service.IsErrProductNotExist(err) {
					log.Warn("Cannot read ODM product copy origin for %d: %v", productID, err)
				}
			}
			for i := range detail.Versions {
				if detail.Versions[i].ID == currentVersion.SourceVersionID {
					ctx.Data["SourcePlan"] = &detail.Versions[i]
					break
				}
			}
		}
		if activeTab == "changes" && canUsePlanTeam {
			if !loadProductSchemeHistory(ctx, currentVersion.ID, pageSize) {
				return
			}
			if ctx.Data["SchemeSnapshot"] == nil {
				history, err := odm_service.ProductWorkspaceHistory(ctx, ctx.Doer, currentVersion.ID)
				if err != nil {
					ctx.ServerErrorAuto(err)
					return
				}
				ctx.Data["WorkspaceHistory"], detailPager = paginateList(ctx, "product_detail", "page", history)
			}
		}
		if activeTab == "bom" || activeTab == "releases" {
			measurement, err := odm_service.MaterialMeasurementOptions(ctx, "", "")
			if err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			ctx.Data["QuantityUnitLabels"] = measurement.UnitLabels
			if canUsePlanTeam {
				cost, err := odm_service.GetProductVersionCost(ctx, ctx.Doer, productID, currentVersion.ID)
				if err != nil {
					ctx.ServerErrorAuto(err)
					return
				}
				ctx.Data["VersionCost"] = cost
				if activeTab == "bom" {
					ctx.Data["BOMCostRows"], detailPager = paginateList(ctx, "product_detail", "page", cost.Lines)
					nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
					ctx.Data["PlanningBOMLocked"] = !currentVersion.HasBranch() && currentVersion.VersionStatus == odm_model.ProductVersionStatusConfirmed
					if nav != nil && nav.HasPerm("odm:product:bom-edit") && odm_service.CanEditPlanningBOM(&currentVersion.ProductVersion) {
						ctx.Data["PlanningBOM"] = true
						ctx.Data["MaterialMeasurements"] = measurement
						if err := loadBOMEditorMaterials(ctx); err != nil {
							ctx.ServerErrorAuto(err)
							return
						}
					}
				}
			}
		}
		if activeTab == "releases" {
			releases, err := odm_service.ListReadableProductReleases(ctx, ctx.Doer, currentVersion.ID)
			if err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			for _, release := range releases {
				if release.ReleaseStatus == odm_model.ProductReleasePendingApproval {
					ctx.Data["HasPendingRelease"] = true
					break
				}
			}
			pageReleases, pager := paginateList(ctx, "product_detail", "page", releases)
			detailPager = pager
			if err := odm_service.FillReleaseCostSnapshots(ctx, pageReleases); err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			ctx.Data["ProductReleases"] = pageReleases
			ctx.Data["ReleaseExtViews"] = odm_service.ReleaseExtForDisplay(ctx, pageReleases)
		}
		if activeTab == "files" {
			if !currentVersion.HasBranch() {
				ctx.Data["FileError"] = "方案开始开发后可使用工程资料。"
			} else if detail.Repository == nil || !currentVersion.BranchExists {
				ctx.Data["FileError"] = "当前方案的工程资料暂不可用，请联系管理员。"
			} else if !canReadCode {
				ctx.Data["FileError"] = "当前账号无法查看该方案的工程资料。"
			} else {
				loadProductFiles(ctx, detail, currentVersion, canUsePlanTeam)
				// File loading can render a 404 or 500. Do not append a second HTML page.
				if ctx.Written() {
					return
				}
			}
		}
	} else if activeTab == "files" {
		ctx.Data["FileError"] = "当前方案暂无可查看的工程资料"
	}
	ctx.Data["ListPager"] = detailPager
	ctx.HTML(http.StatusOK, templates.TplName("odm/product_detail"))
}

// productDetailTab preserves links from earlier versions of the workbench.
func productDetailTab(tab string) string {
	switch tab {
	case "cost", "prices":
		return "releases"
	case "versions":
		return "files"
	case "files", "bom", "changes", "releases", "leads", "orders":
		return tab
	default:
		return "info"
	}
}

// loadProductFiles loads the current branch directory or file.
func loadProductFiles(
	ctx *context.Context,
	detail *odm_service.ProductDetailData,
	version *odm_service.ProductVersionDisplay,
	includePendingChanges bool,
) {
	gitRepo, closer, err := odm_service.OpenProductEngineeringRepository(ctx, detail.Repository)
	if err != nil {
		log.Warn("Cannot open engineering repository for product %d (repo %d): %v", detail.Product.ID, detail.Repository.ID, err)
		ctx.Data["FileError"] = "当前方案的工程资料暂不可用，请联系管理员。"
		return
	}
	defer closer.Close()

	commit, err := gitRepo.GetBranchCommit(ctx, version.BranchName)
	if err != nil {
		ctx.Data["FileError"] = "无法读取当前方案的工程资料"
		return
	}

	ctx.Data["CurrentCommitID"] = commit.ID.String()
	ctx.Data["CurrentCommitURL"] = detail.Repository.CommitLink(commit.ID.String())

	// 切换到提交历史视图
	if ctx.FormString("view") == "history" {
		loadProductCommitHistory(ctx, detail, version, gitRepo, commit)
		return
	}

	rawPath := ctx.FormString("path")
	if strings.ContainsRune(rawPath, '\\') {
		ctx.NotFound()
		return
	}

	treePath := strings.Trim(
		path.Clean("/"+rawPath),
		"/",
	)

	ctx.Data["CurrentPath"] = treePath

	// Root directory or a subdirectory.
	if treePath == "" {
		loadProductDirectory(ctx, detail, version, gitRepo, commit, "", includePendingChanges)
		return
	}

	entry, err := commit.GetTreeEntryByPath(ctx, gitRepo, treePath)
	if err != nil {
		ctx.NotFound()
		return
	}

	if entry.IsDir() {
		loadProductDirectory(ctx, detail, version, gitRepo, commit, treePath, includePendingChanges)
		return
	}

	// A single file is being viewed: always expose basic info,
	// even when the content cannot be previewed in the browser.
	fileSize := entry.GetSize(ctx, gitRepo)
	ctx.Data["FileViewing"] = true
	ctx.Data["FileName"] = path.Base(treePath)
	ctx.Data["FileSize"] = fileSize
	ctx.Data["FileSizeLabel"] = formatProductFileSize(fileSize)
	ctx.Data["ParentURL"] = productFilesDirURL(detail.Product.ID, version.ID, treePath)

	if entry.IsRegular() {
		ctx.Data["FileDownloadURL"] = productFileDownloadURL(detail.Product.ID, version.ID, treePath)
		ctx.Data["FileKindLabel"] = "普通文件"
	} else {
		ctx.Data["FileKindLabel"] = "非常规文件"
		ctx.Data["FileError"] = "该文件类型暂不支持在线预览"
		return
	}

	const maxPreviewSize = 512 * 1024

	if fileSize > maxPreviewSize {
		ctx.Data["FileError"] = "文件超过 512 KB，暂不支持在线预览"
		return
	}

	content, err := entry.Blob(gitRepo).GetBlobBytes(ctx, maxPreviewSize)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	if !typesniffer.DetectContentType(content).IsText() {
		ctx.Data["FileKindLabel"] = "二进制文件"
		ctx.Data["FileError"] = "该文件暂不支持在线预览"
		return
	}

	ctx.Data["FileKindLabel"] = "文本文件"
	ctx.Data["FileIsText"] = true
	ctx.Data["FileContent"] = string(content)
}

func productFilesDirURL(productID, versionID int64, filePath string) string {
	parentPath := path.Dir(filePath)
	if parentPath == "." {
		parentPath = ""
	}
	return fmt.Sprintf(
		"%s/odm/products/%d?tab=files&version_id=%d&path=%s",
		setting.AppSubURL,
		productID,
		versionID,
		url.QueryEscape(parentPath),
	)
}

func productFileDownloadURL(productID, versionID int64, treePath string) string {
	return fmt.Sprintf(
		"%s/odm/products/%d/files/raw?version_id=%d&path=%s",
		setting.AppSubURL,
		productID,
		versionID,
		url.QueryEscape(treePath),
	)
}

func formatProductFileSize(n int64) string {
	const kb = 1024
	switch {
	case n < kb:
		return fmt.Sprintf("%d 字节", n)
	case n < kb*kb:
		return fmt.Sprintf("%.1f KB（%d 字节）", float64(n)/float64(kb), n)
	case n < kb*kb*kb:
		return fmt.Sprintf("%.1f MB（%d 字节）", float64(n)/float64(kb*kb), n)
	default:
		return fmt.Sprintf("%.1f GB（%d 字节）", float64(n)/float64(kb*kb*kb), n)
	}
}

// ProductFileDownload streams a product engineering file as an attachment.
func ProductFileDownload(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	if productID <= 0 {
		ctx.NotFound()
		return
	}

	detail, err := odm_service.GetProductDetail(ctx, ctx.Doer, productID)
	if err != nil {
		if odm_service.IsErrProductNotExist(err) {
			ctx.NotFound()
			return
		}
		ctx.ServerErrorAuto(err)
		return
	}

	permission, err := access_model.GetIndividualUserRepoPermission(
		ctx, detail.Repository, ctx.Doer,
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if !permission.CanRead(unit_model.TypeCode) {
		ctx.NotFound()
		return
	}

	requestedVersionID := ctx.FormInt64("version_id")
	if requestedVersionID > 0 {
		found := false
		for i := range detail.Versions {
			if detail.Versions[i].ID == requestedVersionID {
				found = true
				break
			}
		}
		if !found {
			ctx.NotFound()
			return
		}
	}
	version := selectCurrentProductVersion(
		detail.Versions,
		ctx.FormInt64("version_id"),
		detail.Repository.DefaultBranch,
	)
	if version == nil || !version.BranchExists {
		ctx.NotFound()
		return
	}

	rawPath := ctx.FormString("path")
	if rawPath == "" || strings.ContainsRune(rawPath, '\\') {
		ctx.NotFound()
		return
	}
	treePath := strings.Trim(path.Clean("/"+rawPath), "/")
	if treePath == "" || treePath == ".." || strings.HasPrefix(treePath, "../") {
		ctx.NotFound()
		return
	}

	gitRepo, closer, err := odm_service.OpenProductEngineeringRepository(ctx, detail.Repository)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	defer closer.Close()

	commit, err := gitRepo.GetBranchCommit(ctx, version.BranchName)
	if err != nil {
		ctx.NotFound()
		return
	}

	entry, err := commit.GetTreeEntryByPath(ctx, gitRepo, treePath)
	if err != nil || entry.IsDir() || !entry.IsRegular() {
		ctx.NotFound()
		return
	}

	blob := entry.Blob(gitRepo)
	dataRc, err := blob.DataAsync(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	defer dataRc.Close()

	httplib.ServeUserContentByReader(ctx.Req, ctx.Resp, blob.Size(ctx), dataRc, httplib.ServeHeaderOptions{
		Filename:           path.Base(treePath),
		ContentDisposition: httplib.ContentDispositionAttachment,
	})
}

// loadProductDirectory prepares the directory listing.

func loadProductDirectory(
	ctx *context.Context,
	detail *odm_service.ProductDetailData,
	version *odm_service.ProductVersionDisplay,
	gitRepo *git.Repository,
	commit *git.Commit,
	treePath string,
	includePendingChanges bool,
) {
	var tree *git.Tree

	if treePath == "" {
		tree = commit.Tree()
	} else {
		var err error
		tree, err = commit.SubTree(ctx, gitRepo, treePath)
		if err != nil {
			ctx.NotFound()
			return
		}
	}

	entries, err := tree.ListEntries(ctx, gitRepo)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	// The committed tree is available to readers. Pending changes belong to the
	// caller's workspace and still require the project data permission.
	var pendingChanges []odm_service.CommitWorkspaceChange
	if includePendingChanges {
		pendingChanges, err = odm_service.GetCommitWorkspaceFileChanges(ctx, ctx.Doer, detail.Product.ID, version.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
	}

	pendingByPath := make(map[string]odm_service.CommitWorkspaceChange, len(pendingChanges))
	for _, change := range pendingChanges {
		pendingByPath[change.Path] = change
	}

	items := make([]ProductFileItem, 0, len(entries)+len(pendingChanges))
	existingPaths := make(map[string]bool)

	for _, entry := range entries {
		fullPath := path.Join(treePath, entry.Name())
		existingPaths[fullPath] = true

		fileURL := fmt.Sprintf(
			"%s/odm/products/%d?tab=files&version_id=%d&path=%s",
			setting.AppSubURL,
			detail.Product.ID,
			version.ID,
			url.QueryEscape(fullPath),
		)

		item := ProductFileItem{
			Name:  entry.Name(),
			Path:  fullPath,
			URL:   fileURL,
			Size:  entry.GetSize(ctx, gitRepo),
			IsDir: entry.IsDir(),
		}

		if change, ok := pendingByPath[fullPath]; ok {
			item.PendingOperation = change.Operation

			if change.Operation == "update" {
				item.Size = change.Size
			}
		}

		items = append(items, item)
	}

	// 将尚未进入正式 Branch 的新增文件也显示出来。
	for _, change := range pendingChanges {
		if change.Operation != "create" {
			continue
		}

		if existingPaths[change.Path] {
			continue
		}

		if path.Dir(change.Path) != treePath {
			continue
		}

		items = append(items, ProductFileItem{
			Name:             path.Base(change.Path),
			Path:             change.Path,
			Size:             change.Size,
			PendingOperation: "create",
		})
	}

	ctx.Data["FileItems"] = items

	parentPath := path.Dir(treePath)
	if parentPath == "." {
		parentPath = ""
	}

	parentURL := fmt.Sprintf(
		"%s/odm/products/%d?tab=files&version_id=%d&path=%s",
		setting.AppSubURL,
		detail.Product.ID,
		version.ID,
		url.QueryEscape(parentPath),
	)

	ctx.Data["ParentURL"] = parentURL
}

// selectCurrentProductVersion selects the version displayed by the workspace.
func selectCurrentProductVersion(
	versions []odm_service.ProductVersionDisplay,
	requestedVersionID int64,
	defaultBranch string,
) *odm_service.ProductVersionDisplay {
	// 优先采用用户明确选择的版本。
	if requestedVersionID > 0 {
		for i := range versions {
			if versions[i].ID == requestedVersionID {
				return &versions[i]
			}
		}
	}

	// 默认采用与 Repository 默认分支关联的版本。
	for i := range versions {
		if versions[i].BranchName == defaultBranch {
			return &versions[i]
		}
	}

	// 没有默认分支关联时，使用第一个版本。
	if len(versions) > 0 {
		return &versions[0]
	}

	return nil
}

// loadProductCommitHistory loads commit history for the selected product branch.
func loadProductCommitHistory(
	ctx *context.Context,
	detail *odm_service.ProductDetailData,
	version *odm_service.ProductVersionDisplay,
	gitRepo *git.Repository,
	branchCommit *git.Commit,
) {
	const pageSize = 20

	page := max(ctx.FormInt("page"), 1)

	commits, err := branchCommit.CommitsByRange(
		ctx,
		gitRepo,
		page,
		pageSize,
		"",
		"",
		"",
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["ShowCommitHistory"] = true
	ctx.Data["CommitItems"] = commits
	ctx.Data["CommitPage"] = page
	ctx.Data["HasPreviousCommits"] = page > 1

	hasNext := false

	if len(commits) == pageSize {
		nextCommits, err := branchCommit.CommitsByRange(
			ctx,
			gitRepo,
			page+1,
			pageSize,
			"",
			"",
			"",
		)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		hasNext = len(nextCommits) > 0
	}

	ctx.Data["HasNextCommits"] = hasNext

	buildHistoryURL := func(targetPage int) string {
		params := url.Values{}
		params.Set("tab", "files")
		params.Set("view", "history")
		params.Set("version_id", strconv.FormatInt(version.ID, 10))
		params.Set("page", strconv.Itoa(targetPage))

		return fmt.Sprintf(
			"%s/odm/products/%d?%s",
			setting.AppSubURL,
			detail.Product.ID,
			params.Encode(),
		)
	}

	ctx.Data["PreviousCommitPageURL"] = buildHistoryURL(page - 1)
	ctx.Data["NextCommitPageURL"] = buildHistoryURL(page + 1)

	ctx.Data["FileBrowserURL"] = fmt.Sprintf(
		"%s/odm/products/%d?tab=files&version_id=%d",
		setting.AppSubURL,
		detail.Product.ID,
		version.ID,
	)
}

func loadProductForWrite(ctx *context.Context) *odm_service.ProductDetailData {
	productID := ctx.PathParamInt64("id")
	if productID <= 0 {
		ctx.NotFound()
		return nil
	}
	detail, err := odm_service.GetProductBusinessDetail(ctx, ctx.Doer, productID)
	if err != nil {
		if odm_service.IsErrProductNotExist(err) {
			ctx.NotFound()
			return nil
		}
		ctx.ServerErrorAuto(err)
		return nil
	}
	if err := odm_service.EnsureUserCanWriteProduct(ctx, ctx.Doer, productID); err != nil {
		ctx.NotFound()
		return nil
	}
	return detail
}

// ProductEdit renders the main product information form.
func ProductEdit(ctx *context.Context) {
	detail := loadProductForWrite(ctx)
	if detail == nil {
		return
	}
	versionID := ctx.FormInt64("version_id")
	if !productVersionContextAllowed(ctx, detail.Product.ID, versionID) {
		return
	}
	product := *detail.Product
	if categoryID := ctx.FormInt64("category_id"); categoryID > 0 {
		product.CategoryID = categoryID
	}
	renderProductFields(ctx, &product, versionID)
}

// ProductUpdate saves the main product information.
func ProductUpdate(ctx *context.Context) {
	detail := loadProductForWrite(ctx)
	if detail == nil {
		return
	}
	versionID := ctx.FormInt64("version_id")
	if !productVersionContextAllowed(ctx, detail.Product.ID, versionID) {
		return
	}
	product := *detail.Product
	product.ProductName, product.Description = ctx.FormTrim("product_name"), ctx.FormTrim("description")
	product.CategoryID = ctx.FormInt64("category_id")
	status := ctx.FormTrim("product_status")
	if product.HasRepository() {
		product.ProductStatus = status
	}
	_ = ctx.Req.ParseForm()
	if err := odm_service.UpdateProductMainInfoWithExt(ctx, ctx.Doer, product.ID, product.ProductName, product.CategoryID, product.Description, status, ctx.Req.PostForm); err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		renderProductFields(ctx, &product, versionID)
		return
	}
	ctx.Flash.Success("产品主要信息已更新")
	ctx.Redirect(fmt.Sprintf("%s/odm/products/%d?version_id=%d&tab=info", setting.AppSubURL, product.ID, versionID))
}
