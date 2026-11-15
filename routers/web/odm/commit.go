// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"
	"net/http"
	"path"
	"strings"

	access_model "gitea.dev/models/perm/access"
	"gitea.dev/models/repo"
	unit_model "gitea.dev/models/unit"
	git "gitea.dev/modules/git"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"

	odm_model "gitea.dev/models/odm"
)

const tplCommitWorkspace templates.TplName = "odm/commit_workspace"

const tplCommitForm templates.TplName = "odm/commit_form"

// CommitWorkspace renders the pending engineering file changes.
func CommitWorkspace(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")

	if productID <= 0 || versionID <= 0 {
		ctx.NotFound()
		return
	}

	detail, err := odm_service.GetProductDetail(ctx, productID)
	if err != nil {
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

	if !permission.CanWrite(unit_model.TypeCode) {
		ctx.NotFound()
		return
	}

	var currentVersion *odm_service.ProductVersionDisplay

	for i := range detail.Versions {
		if detail.Versions[i].ID == versionID {
			currentVersion = &detail.Versions[i]
			break
		}
	}

	if currentVersion == nil || !currentVersion.BranchExists {
		ctx.NotFound()
		return
	}

	workspace, changes, err := odm_service.GetCommitWorkspaceChanges(
		ctx,
		ctx.Doer,
		productID,
		versionID,
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "待提交工程资料"
	ctx.Data["Product"] = detail.Product
	ctx.Data["CurrentVersion"] = currentVersion
	ctx.Data["Workspace"] = workspace
	ctx.Data["Changes"] = changes

	// BOM 正式数据及待提交变更
	bomLines, err := odm_service.ListBOMLines(ctx, versionID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	bomPreview, err := odm_service.PreviewBOMChanges(ctx, versionID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	materials, _, err := odm_service.ListMaterials(
		ctx,
		odm_model.MaterialListOptions{
			Status:   "enabled",
			Page:     1,
			PageSize: 1000,
		},
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["BOMLines"] = bomLines
	ctx.Data["BOMChanges"] = bomPreview.Changes
	ctx.Data["BOMMaterials"] = materials

	ctx.Data["FileChangeCount"] = len(changes)
	ctx.Data["BOMChangeCount"] = len(bomPreview.Changes)
	ctx.Data["ChangeCount"] = len(changes) + len(bomPreview.Changes)

	workspaceTab := ctx.FormString("tab")
	if workspaceTab != "bom" {
		workspaceTab = "files"
	}
	ctx.Data["WorkspaceTab"] = workspaceTab

	// 读取当前产品版本 Branch 的仓库根目录文件。
	gitRepo, closer, err := git.RepositoryFromContextOrOpen(
		ctx,
		detail.Repository,
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	defer closer.Close()

	commit, err := gitRepo.GetBranchCommit(ctx, currentVersion.BranchName)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	// 复用产品详情页已有的文件目录加载方法。
	loadProductDirectory(
		ctx,
		detail,
		currentVersion,
		gitRepo,
		commit,
		"",
	)

	ctx.HTML(http.StatusOK, tplCommitWorkspace)
}

// UploadWorkspaceFile uploads a file into the ODM commit workspace.
func UploadWorkspaceFile(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")

	if productID <= 0 || versionID <= 0 {
		ctx.NotFound()
		return
	}

	detail, err := odm_service.GetProductDetail(ctx, productID)
	if err != nil {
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

	if !permission.CanWrite(unit_model.TypeCode) {
		ctx.NotFound()
		return
	}

	versionExists := false
	for _, version := range detail.Versions {
		if version.ID == versionID && version.BranchExists {
			versionExists = true
			break
		}
	}

	if !versionExists {
		ctx.NotFound()
		return
	}

	redirectURL := setting.AppSubURL +
		fmt.Sprintf("/odm/products/%d/workspace?version_id=%d",
			productID, versionID)

	maxSize := setting.Repository.Upload.FileMaxSize * 1024 * 1024
	if maxSize <= 0 {
		maxSize = 50 * 1024 * 1024
	}

	ctx.Req.Body = http.MaxBytesReader(ctx.Resp, ctx.Req.Body, maxSize)

	if err := ctx.Req.ParseMultipartForm(32 << 20); err != nil {
		ctx.Flash.Error("上传文件请求无效")
		ctx.Redirect(redirectURL)
		return
	}

	// Parse multiple uploaded files.
	if ctx.Req.MultipartForm == nil {
		ctx.Flash.Error("请选择工程资料")
		ctx.Redirect(redirectURL)
		return
	}

	defer ctx.Req.MultipartForm.RemoveAll()

	fileHeaders := ctx.Req.MultipartForm.File["files"]
	if len(fileHeaders) == 0 {
		ctx.Flash.Error("请选择至少一个文件")
		ctx.Redirect(redirectURL)
		return
	}

	for _, header := range fileHeaders {
		if header.Size > maxSize {
			ctx.Flash.Error("文件超过允许的上传大小: " + header.Filename)
			ctx.Redirect(redirectURL)
			return
		}

		// Only keep the filename. No directory paths are accepted.
		fileName := path.Base(strings.ReplaceAll(header.Filename, "\\", "/"))
		if fileName == "" || fileName == "." || fileName == "/" {
			ctx.Flash.Error("文件名不合法")
			ctx.Redirect(redirectURL)
			return
		}

		// Detect create or update automatically.
		operation, err := odm_service.DetectWorkspaceFileOperation(
			ctx,
			ctx.Doer,
			productID,
			versionID,
			fileName,
		)
		if err != nil {
			ctx.Flash.Error(err.Error())
			ctx.Redirect(redirectURL)
			return
		}

		file, err := header.Open()
		if err != nil {
			ctx.Flash.Error("读取上传文件失败: " + fileName)
			ctx.Redirect(redirectURL)
			return
		}

		uploadRecord, uploadErr := repo.NewUpload(
			ctx,
			fileName,
			nil,
			file,
		)
		closeErr := file.Close()

		if uploadErr != nil {
			ctx.ServerErrorAuto(uploadErr)
			return
		}

		if closeErr != nil {
			_ = repo.DeleteUploadByUUID(ctx, uploadRecord.UUID)
			ctx.ServerErrorAuto(closeErr)
			return
		}

		if err := odm_service.RegisterWorkspaceUpload(
			ctx,
			ctx.Doer,
			productID,
			versionID,
			uploadRecord,
			fileName,
			operation,
			header.Size,
		); err != nil {
			_ = repo.DeleteUploadByUUID(ctx, uploadRecord.UUID)
			ctx.Flash.Error(err.Error())
			ctx.Redirect(redirectURL)
			return
		}
	}

	ctx.Flash.Success("所选文件已加入待提交工作区")
	ctx.Redirect(redirectURL)
}

// DeleteWorkspaceFile registers an existing file for deletion.
func DeleteWorkspaceFile(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")
	filePath := strings.TrimSpace(ctx.FormString("path"))

	if productID <= 0 || versionID <= 0 || filePath == "" {
		ctx.NotFound()
		return
	}

	detail, err := odm_service.GetProductDetail(ctx, productID)
	if err != nil {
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

	if !permission.CanWrite(unit_model.TypeCode) {
		ctx.NotFound()
		return
	}

	redirectURL := fmt.Sprintf(
		"%s/odm/products/%d/workspace?version_id=%d",
		setting.AppSubURL, productID, versionID,
	)

	versionExists := false
	for _, version := range detail.Versions {
		if version.ID == versionID && version.BranchExists {
			versionExists = true
			break
		}
	}

	if !versionExists {
		ctx.NotFound()
		return
	}

	err = odm_service.RegisterWorkspaceDelete(
		ctx,
		ctx.Doer,
		productID,
		versionID,
		filePath,
	)
	if err != nil {
		ctx.Flash.Error("登记文件删除失败：" + err.Error())
		ctx.Redirect(redirectURL)
		return
	}

	ctx.Flash.Success("文件已加入待提交删除清单")
	ctx.Redirect(redirectURL)
}

// RemoveWorkspaceFileChange cancels one pending file operation.
func RemoveWorkspaceFileChange(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")
	filePath := strings.TrimSpace(ctx.FormString("path"))

	if productID <= 0 || versionID <= 0 || filePath == "" {
		ctx.NotFound()
		return
	}

	redirectURL := fmt.Sprintf(
		"%s/odm/products/%d/workspace?version_id=%d",
		setting.AppSubURL,
		productID,
		versionID,
	)

	detail, err := odm_service.GetProductDetail(ctx, productID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	permission, err := access_model.GetIndividualUserRepoPermission(
		ctx,
		detail.Repository,
		ctx.Doer,
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	if !permission.CanWrite(unit_model.TypeCode) {
		ctx.NotFound()
		return
	}

	versionExists := false
	for _, version := range detail.Versions {
		if version.ID == versionID && version.BranchExists {
			versionExists = true
			break
		}
	}

	if !versionExists {
		ctx.NotFound()
		return
	}

	err = odm_service.RemoveWorkspaceChange(
		ctx,
		ctx.Doer,
		productID,
		versionID,
		filePath,
	)
	if err != nil {
		ctx.Flash.Error("撤销变更失败：" + err.Error())
		ctx.Redirect(redirectURL)
		return
	}

	ctx.Flash.Success("已撤销该文件的待提交变更")
	ctx.Redirect(redirectURL)
}

// CommitForm renders the ODM engineering change form.
func CommitForm(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")

	if productID <= 0 || versionID <= 0 {
		ctx.NotFound()
		return
	}

	detail, err := odm_service.GetProductDetail(ctx, productID)
	if err != nil {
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

	if !permission.CanWrite(unit_model.TypeCode) {
		ctx.NotFound()
		return
	}

	var currentVersion *odm_service.ProductVersionDisplay

	for i := range detail.Versions {
		if detail.Versions[i].ID == versionID {
			currentVersion = &detail.Versions[i]
			break
		}
	}

	if currentVersion == nil || !currentVersion.BranchExists {
		ctx.NotFound()
		return
	}

	workspace, changes, err := odm_service.GetCommitWorkspaceChanges(
		ctx,
		ctx.Doer,
		productID,
		versionID,
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	if len(changes) == 0 {
		ctx.Flash.Warning("当前没有待提交的文件变更")
		ctx.Redirect(fmt.Sprintf(
			"%s/odm/products/%d/workspace?version_id=%d",
			setting.AppSubURL, productID, versionID,
		))
		return
	}

	issues, err := odm_service.ListOpenCommitIssues(ctx, productID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["Title"] = "提交工程资料变更"
	ctx.Data["Product"] = detail.Product
	ctx.Data["CurrentVersion"] = currentVersion
	ctx.Data["Workspace"] = workspace
	ctx.Data["Changes"] = changes
	ctx.Data["ChangeCount"] = len(changes)
	ctx.Data["OpenIssues"] = issues

	ctx.HTML(http.StatusOK, tplCommitForm)
}

// CommitFormPost executes the ODM engineering file commit.
func CommitFormPost(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")

	title := strings.TrimSpace(ctx.FormString("title"))
	reason := strings.TrimSpace(ctx.FormString("reason"))
	description := strings.TrimSpace(ctx.FormString("description"))

	issueIndex := ctx.FormInt64("issue_index")

	if issueIndex < 0 {
		issueIndex = 0
	}

	if productID <= 0 || versionID <= 0 {
		ctx.NotFound()
		return
	}

	redirectURL := fmt.Sprintf(
		"%s/odm/products/%d/workspace?version_id=%d",
		setting.AppSubURL, productID, versionID,
	)

	if title == "" || reason == "" {
		ctx.Flash.Error("变更标题和变更原因不能为空")
		ctx.Redirect(
			fmt.Sprintf(
				"%s/odm/products/%d/commit?version_id=%d",
				setting.AppSubURL, productID, versionID,
			),
		)
		return
	}

	// Verify product repository permission.
	detail, err := odm_service.GetProductDetail(ctx, productID)
	if err != nil {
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

	if !permission.CanWrite(unit_model.TypeCode) {
		ctx.NotFound()
		return
	}

	// Execute the actual Git commit.
	commitSHA, err := odm_service.CommitODMWorkspace(
		ctx,
		ctx.Doer,
		productID,
		versionID,
		title,
		reason,
		description,
		issueIndex,
	)
	if err != nil {
		if commitSHA != "" {
			ctx.Flash.Warning(
				"Git Commit 已成功，Commit SHA：" +
					commitSHA + "。但后续处理未完全成功：" + err.Error(),
			)
			ctx.Redirect(fmt.Sprintf(
				"%s/odm/products/%d",
				setting.AppSubURL, productID,
			))
			return
		}

		ctx.Flash.Error("提交失败：" + err.Error())
		ctx.Redirect(redirectURL)
		return
	}

	ctx.Flash.Success(
		"工程资料提交成功，Commit SHA：" + commitSHA,
	)

	ctx.Redirect(fmt.Sprintf(
		"%s/odm/products/%d",
		setting.AppSubURL, productID,
	))
}
