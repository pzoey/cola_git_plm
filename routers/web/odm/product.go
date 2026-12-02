// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"encoding/json"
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
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/modules/typesniffer"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

const (
	tplProductCreate             templates.TplName = "odm/product_create"
	tplProductVersionCreate      templates.TplName = "odm/product_version_create"
	tplProductVersionFromRelease templates.TplName = "odm/product_version_from_release"
	tplProductDerive             templates.TplName = "odm/product_derive"
	tplProductEdit               templates.TplName = "odm/product_edit"
)

// ProductAttributeResponse represents one dynamic product attribute.
type ProductAttributeResponse struct {
	AttributeID   int64  `json:"attribute_id"`
	AttributeCode string `json:"attribute_code"`
	AttributeName string `json:"attribute_name"`
	DataType      string `json:"data_type"`
	Unit          string `json:"unit"`
	Required      bool   `json:"required"`
	Visible       bool   `json:"visible"`
	Editable      bool   `json:"editable"`
	DefaultValue  string `json:"default_value"`
	Options       any    `json:"options"`
}

// ProductAttributes returns the product-level attributes
// configured for a category.
func ProductAttributes(ctx *context.Context) {
	categoryID := ctx.PathParamInt64("id")
	if categoryID <= 0 {
		ctx.JSONError("产品分类ID不正确")
		return
	}

	scope := ctx.FormString("scope")
	if scope == "" {
		scope = "product"
	}
	if scope != "product" && scope != "version" {
		ctx.JSONError("属性所属范围不正确")
		return
	}

	configurations, err := odm_service.ListCategoryAttributeConfigs(
		ctx,
		categoryID,
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	result := make([]ProductAttributeResponse, 0)

	for _, config := range configurations {
		if config.ValueScope != scope || !config.Visible {
			continue
		}

		attribute, err := odm_service.GetAttribute(ctx, config.AttributeID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}

		if attribute.Status != "enabled" {
			continue
		}

		var options any

		if attribute.OptionsJSON != "" {
			if err := json.Unmarshal(
				[]byte(attribute.OptionsJSON),
				&options,
			); err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
		}

		result = append(result, ProductAttributeResponse{
			AttributeID:   attribute.ID,
			AttributeCode: attribute.AttributeCode,
			AttributeName: attribute.AttributeName,
			DataType:      attribute.DataType,
			Unit:          attribute.Unit,
			Required:      config.Required,
			Visible:       config.Visible,
			Editable:      config.Editable,
			DefaultValue:  attribute.DefaultValue,
			Options:       options,
		})
	}

	ctx.JSON(http.StatusOK, result)
}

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

	detail, err := odm_service.GetProductDetail(ctx, ctx.Doer, productID)
	if err != nil {
		if odm_service.IsErrProductNotExist(err) {
			ctx.NotFound()
			return
		}
		ctx.ServerErrorAuto(err)
		return
	}

	// An explicitly requested version must be in the caller's ProductTeam whitelist.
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

	// Repository permission check.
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

	// Select product version.
	versionID := ctx.FormInt64("version_id")
	var currentVersion *odm_service.ProductVersionDisplay

	for i := range detail.Versions {
		if detail.Versions[i].ID == versionID && versionID > 0 {
			currentVersion = &detail.Versions[i]
			break
		}
	}

	if currentVersion == nil {
		for i := range detail.Versions {
			if detail.Versions[i].BranchName == detail.Repository.DefaultBranch {
				currentVersion = &detail.Versions[i]
				break
			}
		}
	}

	if currentVersion == nil && len(detail.Versions) > 0 {
		currentVersion = &detail.Versions[0]
	}

	activeTab := ctx.FormString("tab")

	switch activeTab {
	case "milestones":
		activeTab = "tasks"
	case "", "versions":
		activeTab = "files"
	case "files", "info", "bom", "cost", "tasks", "releases", "members":
	default:
		// 未知页签回到工程资料，避免主区空白。
		activeTab = "files"
	}

	ctx.Data["Title"] = detail.Product.ProductName + " · 工程工作台"
	ctx.Data["Product"] = detail.Product
	ctx.Data["Repository"] = detail.Repository
	ctx.Data["CreatorName"] = detail.CreatorName
	ctx.Data["ProductAttributes"] = detail.ProductAttributes
	ctx.Data["ProductExtView"] = odm_service.ProductExtForDisplay(ctx, detail.Product)
	ctx.Data["Versions"] = detail.Versions
	ctx.Data["RelatedProducts"] = detail.RelatedProducts

	// 当前 Branch 的统一业务待办。
	branchTasks := make([]*odm_model.ProjectTask, 0)

	if currentVersion != nil {
		branchTasks, err = odm_service.ProductWorkbenchTasks(
			ctx, ctx.Doer,
			currentVersion.ID,
		)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
	}

	ctx.Data["BranchTasks"] = branchTasks
	var detailPager *ListPager
	if activeTab == "tasks" {
		ctx.Data["TaskRows"], detailPager = paginateList(ctx, "product_detail", "page", branchTasks)
	}
	if currentVersion != nil {
		history, err := odm_service.ProductWorkspaceHistory(ctx, ctx.Doer, currentVersion.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		if len(history) > 5 {
			history = history[:5]
		}
		ctx.Data["WorkspaceHistory"] = history
		ctx.Data["CanWriteVersion"] = odm_service.EnsureUserCanWriteProductVersion(ctx, ctx.Doer, productID, currentVersion.ID) == nil
	}

	if currentVersion != nil {
		versionAttributes, err := odm_service.VersionAttributeDisplays(ctx, detail.Product.CategoryID, currentVersion.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["VersionAttributeDisplays"] = versionAttributes
		ctx.Data["VersionExtView"] = odm_service.VersionExtForDisplay(ctx, detail.Product, &currentVersion.ProductVersion)
	}
	ctx.Data["CurrentVersion"] = currentVersion
	ctx.Data["CurrentVersionID"] = int64(0)
	if currentVersion != nil {
		ctx.Data["CurrentVersionID"] = currentVersion.ID
	}

	ctx.Data["ActiveTab"] = activeTab
	ctx.Data["CanWriteCode"] = permission.CanWrite(unit_model.TypeCode)

	// 当前产品分支团队。
	if activeTab == "members" && currentVersion != nil {
		team, err := odm_service.GetProductTeamDisplay(
			ctx,
			currentVersion.ID,
		)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}

		ctx.Data["ProductTeam"] = team.Team
		ctx.Data["ProductTeamMembers"] = team.Members
		ctx.Data["ProductTeamRows"], detailPager = paginateList(ctx, "product_detail", "page", team.Members)
		ctx.Data["ProductTeamSyncCheck"] = team.SyncCheck
		ctx.Data["CanManageProductTeam"] = odm_service.EnsureUserCanManageProductTeam(ctx, ctx.Doer, currentVersion.ID) == nil
	}

	if activeTab == "bom" && currentVersion != nil {
		workspace, _, err := odm_service.GetCommitWorkspaceChanges(
			ctx,
			ctx.Doer,
			productID,
			currentVersion.ID,
		)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}

		bomLines, err := odm_service.ListBOMLines(
			ctx,
			currentVersion.ID,
			workspace.WorkspaceUUID,
		)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["BOMLines"], detailPager = paginateList(ctx, "product_detail", "page", bomLines)
	}

	// 成本与价格档（T10）：只读正式 BOM 与询价单有效单价，售价由系统计算。
	if activeTab == "cost" && currentVersion != nil {
		cost, err := odm_service.GetProductVersionCost(ctx, ctx.Doer, productID, currentVersion.ID)
		if err != nil {
			if odm_service.IsErrProductNotExist(err) {
				ctx.NotFound()
				return
			}
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["VersionCost"] = cost
	}

	// 正式发版记录。发版审批状态影响页头按钮和侧栏标签，所有页签都需要计算；
	// 成本快照只在正式发布页签展示时填充。
	ctx.Data["HasPendingRelease"] = false
	if currentVersion != nil {
		releases, err := odm_service.ListProductReleases(
			ctx,
			currentVersion.ID,
		)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}

		hasPendingRelease := false

		for _, release := range releases {
			if release.ReleaseStatus ==
				odm_model.ProductReleasePendingApproval {
				hasPendingRelease = true
				break
			}
		}
		ctx.Data["HasPendingRelease"] = hasPendingRelease

		if activeTab == "releases" {
			pageReleases, pager := paginateList(ctx, "product_detail", "page", releases)
			detailPager = pager
			if err := odm_service.FillReleaseCostSnapshots(ctx, pageReleases); err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			ctx.Data["ProductReleases"] = pageReleases
			ctx.Data["ProductReleaseTotal"] = len(releases)
		}
	}

	if activeTab == "files" {
		if currentVersion == nil || !currentVersion.BranchExists {
			ctx.Data["FileError"] = "当前产品尚无可用的研发分支"
		} else {
			loadProductFiles(ctx, detail, currentVersion)
		}
	}

	ctx.Data["ListPager"] = detailPager
	ctx.HTML(http.StatusOK, templates.TplName("odm/product_detail"))
}

// loadProductFiles loads the current branch directory or file.
func loadProductFiles(
	ctx *context.Context,
	detail *odm_service.ProductDetailData,
	version *odm_service.ProductVersionDisplay,
) {
	gitRepo, closer, err := git.RepositoryFromContextOrOpen(
		ctx, detail.Repository,
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	defer closer.Close()

	commit, err := gitRepo.GetBranchCommit(ctx, version.BranchName)
	if err != nil {
		ctx.Data["FileError"] = "无法读取当前研发分支"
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
		loadProductDirectory(ctx, detail, version, gitRepo, commit, "")
		return
	}

	entry, err := commit.GetTreeEntryByPath(ctx, gitRepo, treePath)
	if err != nil {
		ctx.NotFound()
		return
	}

	if entry.IsDir() {
		loadProductDirectory(ctx, detail, version, gitRepo, commit, treePath)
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

	gitRepo, closer, err := git.RepositoryFromContextOrOpen(ctx, detail.Repository)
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

	// 读取当前用户、当前版本的待提交文件变更。
	pendingChanges, err := odm_service.GetCommitWorkspaceFileChanges(
		ctx,
		ctx.Doer,
		detail.Product.ID,
		version.ID,
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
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
	detail, err := odm_service.GetProductDetail(ctx, ctx.Doer, productID)
	if err != nil {
		if odm_service.IsErrProductNotExist(err) {
			ctx.NotFound()
			return nil
		}
		ctx.ServerErrorAuto(err)
		return nil
	}
	permission, err := access_model.GetIndividualUserRepoPermission(ctx, detail.Repository, ctx.Doer)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return nil
	}
	if !permission.CanWrite(unit_model.TypeCode) {
		ctx.Flash.Error("没有权限编辑该产品")
		ctx.Redirect(setting.AppSubURL + fmt.Sprintf("/odm/products/%d", productID))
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
	renderProductFields(ctx, &product, versionID, nil)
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
	attributes, err := readWizardAttributes(ctx, "attributes")
	product := *detail.Product
	product.ProductName, product.Description = ctx.FormTrim("product_name"), ctx.FormTrim("description")
	product.CategoryID, product.ProductStatus = ctx.FormInt64("category_id"), ctx.FormTrim("product_status")
	if err == nil {
		_ = ctx.Req.ParseForm()
		err = odm_service.UpdateProductMainInfoWithExt(ctx, ctx.Doer, product.ID, product.ProductName, product.CategoryID, product.Description, product.ProductStatus, attributes, ctx.Req.PostForm)
	}
	if err != nil {
		ctx.Data["ErrorMsg"] = err.Error()
		renderProductFields(ctx, &product, versionID, attributes)
		return
	}
	ctx.Flash.Success("产品主要信息已更新")
	ctx.Redirect(fmt.Sprintf("%s/odm/products/%d?version_id=%d&tab=info", setting.AppSubURL, product.ID, versionID))
}
