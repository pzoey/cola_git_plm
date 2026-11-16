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

// ProductNew renders the new product creation page.
func ProductNew(ctx *context.Context) {
	categories, _, err := odm_service.ListCategories(
		ctx,
		odm_model.CategoryListOptions{
			Status:   "enabled",
			Page:     1,
			PageSize: 1000,
		},
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "创建全新产品"
	ctx.Data["Categories"] = categories

	ctx.HTML(http.StatusOK, tplProductCreate)
}

// ProductCreate handles new product submission.
func ProductCreate(ctx *context.Context) {
	if err := ctx.Req.ParseForm(); err != nil {
		ctx.Flash.Error("读取产品表单失败。", true)
		ctx.Redirect(setting.AppSubURL + "/odm/products/new")
		return
	}

	input := odm_service.ProductInput{
		ProductName:        ctx.FormString("product_name"),
		ProductCode:        ctx.FormString("product_code"),
		CategoryID:         ctx.FormInt64("category_id"),
		Description:        ctx.FormString("description"),
		VersionCode:        ctx.FormString("version_code"),
		VersionName:        ctx.FormString("version_name"),
		VersionDescription: ctx.FormString("version_description"),
		Attributes:         make(map[int64]string),
	}

	// 接收动态属性。
	// 前端字段名称：attributes[属性ID]
	for key, values := range ctx.Req.Form {
		if !strings.HasPrefix(key, "attributes[") ||
			!strings.HasSuffix(key, "]") {
			continue
		}

		idText := strings.TrimSuffix(
			strings.TrimPrefix(key, "attributes["),
			"]",
		)

		attributeID, err := strconv.ParseInt(idText, 10, 64)
		if err != nil || attributeID <= 0 {
			ctx.Flash.Error("产品属性参数不正确。", true)
			ctx.Redirect(setting.AppSubURL + "/odm/products/new")
			return
		}

		encoded, err := json.Marshal(values)
		if err != nil {
			ctx.Flash.Error("产品属性数据格式不正确。", true)
			ctx.Redirect(setting.AppSubURL + "/odm/products/new")
			return
		}

		input.Attributes[attributeID] = string(encoded)
	}

	product, err := odm_service.CreateProduct(
		ctx,
		ctx.Doer,
		input,
	)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + "/odm/products/new")
		return
	}

	ctx.Flash.Success("产品创建成功。")
	ctx.Redirect(setting.AppSubURL + "/odm/products")

	_ = product
}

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
		if config.ValueScope != "product" || !config.Visible {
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
	case "", "versions":
		activeTab = "files"
	}

	ctx.Data["Title"] = detail.Product.ProductName + " · 工程工作台"
	ctx.Data["Product"] = detail.Product
	ctx.Data["Repository"] = detail.Repository
	ctx.Data["CreatorName"] = detail.CreatorName
	ctx.Data["ProductAttributes"] = detail.ProductAttributes
	ctx.Data["Versions"] = detail.Versions
	ctx.Data["RelatedProducts"] = detail.RelatedProducts

	// 当前 Branch 的统一业务待办。
	branchTasks := make([]*odm_model.ProjectTask, 0)

	if currentVersion != nil {
		branchTasks, err = odm_service.ListOpenProjectTasksByProductVersion(
			ctx,
			currentVersion.ID,
		)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
	}

	ctx.Data["BranchTasks"] = branchTasks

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
	}

	if activeTab == "bom" && currentVersion != nil {
		bomLines, err := odm_service.ListBOMLines(ctx, currentVersion.ID)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["BOMLines"] = bomLines
	}

	// 正式发版记录
	if activeTab == "releases" && currentVersion != nil {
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

		ctx.Data["ProductReleases"] = releases
		ctx.Data["HasPendingRelease"] = hasPendingRelease
	}

	if activeTab == "files" {
		if currentVersion == nil || !currentVersion.BranchExists {
			ctx.Data["FileError"] = "当前产品尚无可用的研发分支"
		} else {
			loadProductFiles(ctx, detail, currentVersion)
		}
	}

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

type ProductReleaseOption struct {
	ID             int64
	ReleaseVersion string
	GitTag         string
	CommitSHA      string
}

// ProductVersionFromReleaseNew renders the version upgrade form.
func ProductVersionFromReleaseNew(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")

	product, err := odm_service.GetProduct(ctx, ctx.Doer, productID)
	if err != nil {
		ctx.NotFound()
		return
	}

	versions, err := odm_model.ListProductVersions(ctx, productID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	sourceVersionID := ctx.FormInt64("source_version_id")
	releases := make([]ProductReleaseOption, 0)

	if sourceVersionID > 0 {
		validVersion := false

		for _, version := range versions {
			if version.ID == sourceVersionID {
				validVersion = true
				break
			}
		}

		if !validVersion {
			ctx.NotFound()
			return
		}

		items, err := odm_service.ListProductReleases(
			ctx,
			sourceVersionID,
		)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}

		for _, item := range items {
			if item.ReleaseStatus != odm_model.ProductReleaseReleased {
				continue
			}

			releases = append(releases, ProductReleaseOption{
				ID:             item.ID,
				ReleaseVersion: item.ReleaseVersion,
				GitTag:         item.GitTag,
				CommitSHA:      item.CommitSHA,
			})
		}
	}

	ctx.Data["Title"] = "创建升级版本"
	ctx.Data["Product"] = product
	ctx.Data["Versions"] = versions
	ctx.Data["SourceVersionID"] = sourceVersionID
	ctx.Data["Releases"] = releases

	ctx.HTML(
		http.StatusOK,
		tplProductVersionFromRelease,
	)
}

// ProductVersionFromReleaseCreate creates a new version from a release.
func ProductVersionFromReleaseCreate(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")

	input := odm_service.ProductVersionFromReleaseInput{
		ProductID:   productID,
		ReleaseID:   ctx.FormInt64("release_id"),
		VersionCode: ctx.FormString("version_code"),
		VersionName: ctx.FormString("version_name"),
		Description: ctx.FormString("description"),
	}

	version, err := odm_service.CreateProductVersionFromRelease(
		ctx,
		ctx.Doer,
		input,
	)
	if err != nil {
		ctx.Flash.Error(err.Error(), true)
		ctx.Redirect(
			setting.AppSubURL +
				fmt.Sprintf("/odm/products/%d/versions/new", productID),
		)
		return
	}

	ctx.Flash.Success("升级版本创建成功。")
	ctx.Redirect(
		setting.AppSubURL +
			fmt.Sprintf(
				"/odm/products/%d?version_id=%d",
				productID,
				version.ID,
			),
	)
}

// ProductDeriveNew renders the product derivation form.
func ProductDeriveNew(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")

	product, err := odm_service.GetProduct(ctx, ctx.Doer, productID)
	if err != nil {
		ctx.NotFound()
		return
	}

	versions, err := odm_model.ListProductVersions(ctx, productID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	sourceVersionID := ctx.FormInt64("source_version_id")
	releases := make([]ProductReleaseOption, 0)

	if sourceVersionID > 0 {
		validVersion := false

		for _, version := range versions {
			if version.ID == sourceVersionID {
				validVersion = true
				break
			}
		}

		if !validVersion {
			ctx.NotFound()
			return
		}

		items, err := odm_service.ListProductReleases(
			ctx,
			sourceVersionID,
		)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}

		for _, item := range items {
			if item.ReleaseStatus != odm_model.ProductReleaseReleased {
				continue
			}

			releases = append(releases, ProductReleaseOption{
				ID:             item.ID,
				ReleaseVersion: item.ReleaseVersion,
				GitTag:         item.GitTag,
				CommitSHA:      item.CommitSHA,
			})
		}
	}

	ctx.Data["Title"] = "派生新产品"
	ctx.Data["Product"] = product
	ctx.Data["Versions"] = versions
	ctx.Data["SourceVersionID"] = sourceVersionID
	ctx.Data["Releases"] = releases

	ctx.HTML(
		http.StatusOK,
		tplProductDerive,
	)
}

// ProductDeriveCreate creates a new independent derived product.
func ProductDeriveCreate(ctx *context.Context) {
	sourceProductID := ctx.PathParamInt64("id")
	sourceVersionID := ctx.FormInt64("source_version_id")

	redirectURL := setting.AppSubURL +
		fmt.Sprintf(
			"/odm/products/%d/derive?source_version_id=%d",
			sourceProductID,
			sourceVersionID,
		)

	input := odm_service.DeriveProductInput{
		SourceProductID:    sourceProductID,
		SourceReleaseID:    ctx.FormInt64("release_id"),
		ProductCode:        ctx.FormString("product_code"),
		ProductName:        ctx.FormString("product_name"),
		Description:        ctx.FormString("description"),
		VersionCode:        ctx.FormString("version_code"),
		VersionName:        ctx.FormString("version_name"),
		VersionDescription: ctx.FormString("version_description"),
	}

	product, err := odm_service.DeriveProductFromRelease(
		ctx,
		ctx.Doer,
		input,
	)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(redirectURL)
		return
	}

	ctx.Flash.Success("新产品派生成功。")

	ctx.Redirect(
		setting.AppSubURL +
			fmt.Sprintf("/odm/products/%d", product.ID),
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
	categories, _, err := odm_service.ListCategories(ctx, odm_model.CategoryListOptions{
		Status:       "enabled",
		CategoryType: odm_model.CategoryTypeProduct,
		Page:         1,
		PageSize:     1000,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "编辑主要信息"
	ctx.Data["Product"] = detail.Product
	ctx.Data["Categories"] = categories
	ctx.Data["CurrentVersionID"] = ctx.FormInt64("version_id")
	ctx.HTML(http.StatusOK, tplProductEdit)
}

// ProductUpdate saves the main product information.
func ProductUpdate(ctx *context.Context) {
	detail := loadProductForWrite(ctx)
	if detail == nil {
		return
	}
	versionID := ctx.FormInt64("version_id")
	redirectURL := setting.AppSubURL + fmt.Sprintf("/odm/products/%d", detail.Product.ID)
	if versionID > 0 {
		redirectURL += fmt.Sprintf("?version_id=%d", versionID)
	}
	err := odm_service.UpdateProductMainInfo(
		ctx,
		ctx.Doer,
		detail.Product.ID,
		ctx.FormTrim("product_name"),
		ctx.FormInt64("category_id"),
		ctx.FormTrim("description"),
		ctx.FormTrim("product_status"),
	)
	if err != nil {
		ctx.Flash.Error(err.Error())
		editURL := setting.AppSubURL + fmt.Sprintf("/odm/products/%d/edit", detail.Product.ID)
		if versionID > 0 {
			editURL += fmt.Sprintf("?version_id=%d", versionID)
		}
		ctx.Redirect(editURL)
		return
	}
	ctx.Flash.Success("产品主要信息已更新")
	ctx.Redirect(redirectURL)
}
