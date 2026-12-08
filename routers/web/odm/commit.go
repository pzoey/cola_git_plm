// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	stdcontext "context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"gitea.dev/models/db"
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

type WorkspaceChangeItem struct {
	DraftUUID   string
	Category    string
	Target      string
	Operation   string
	Description string
	RecordID    int64
	CreatedAt   time.Time
}

// loadRequestedCommitWorkspace loads one explicitly requested workspace round.
// It writes 404 on any mismatch and never creates a draft.
func loadRequestedCommitWorkspace(ctx *context.Context, productID, versionID, workspaceID int64) (*odm_model.CommitWorkspace, []odm_service.CommitWorkspaceChange) {
	workspace := new(odm_model.CommitWorkspace)
	has, err := db.GetEngine(ctx).ID(workspaceID).Get(workspace)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return nil, nil
	}
	if !has || workspace.ProductID != productID || workspace.ProductVersionID != versionID {
		ctx.NotFound()
		return nil, nil
	}
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil || version.ProductID != productID {
		ctx.NotFound()
		return nil, nil
	}
	current, err := isCurrentWorkspaceRound(ctx, ctx.Doer, workspace, version)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return nil, nil
	}
	if !current {
		ctx.NotFound()
		return nil, nil
	}
	changes := make([]odm_service.CommitWorkspaceChange, 0)
	if workspace.ChangesJSON != "" {
		if err := json.Unmarshal([]byte(workspace.ChangesJSON), &changes); err != nil {
			ctx.ServerErrorAuto(fmt.Errorf("解析工作区文件清单失败: %w", err))
			return nil, nil
		}
	}
	return workspace, changes
}

// CommitWorkspace renders the pending engineering file changes.
func CommitWorkspace(ctx *context.Context) {
	// T16: the workspace keeps its full width working layout without the side menu.
	hideSideMenu(ctx)
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")

	if productID <= 0 || versionID <= 0 {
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

	var workspace *odm_model.CommitWorkspace
	var changes []odm_service.CommitWorkspaceChange
	if workspaceID := ctx.FormInt64("workspace_id"); workspaceID > 0 {
		// 从工程变更记录进入指定轮次：只读取该记录，不调用 GetOrCreate，
		// 确认它就是当前版本会打开的、仍可办理的那一轮，否则 404。
		workspace, changes = loadRequestedCommitWorkspace(ctx, productID, versionID, workspaceID)
		if ctx.Written() {
			return
		}
	} else {
		workspace, changes, err = odm_service.GetCommitWorkspaceChanges(
			ctx,
			ctx.Doer,
			productID,
			versionID,
		)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
	}

	ctx.Data["Title"] = "待提交工程资料"
	ctx.Data["Product"] = detail.Product
	ctx.Data["CurrentVersion"] = currentVersion
	ctx.Data["Workspace"] = workspace
	ctx.Data["Changes"] = changes
	ctx.Data["WorkspaceStatusLabel"] = odm_service.WorkspaceStatusLabel(workspace.Status)
	if workspace.TaskID > 0 {
		// 与任务详情、工程变更记录一致：按任务读取权限决定是否给链接。
		taskTitle := workspace.TaskTitle
		taskReadable, taskDenied := false, false
		if task, taskErr := odm_service.GetProjectTaskByID(ctx, workspace.TaskID); taskErr == nil {
			readable, err := odm_service.CanReadProjectTask(ctx, ctx.Doer, task)
			if err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			if readable {
				taskReadable = true
				if taskTitle == "" {
					taskTitle = task.TaskTitle
				}
			} else {
				taskDenied = true
			}
		}
		if taskTitle == "" {
			taskTitle = fmt.Sprintf("任务 #%d", workspace.TaskID)
		}
		ctx.Data["WorkspaceTaskTitle"] = taskTitle
		ctx.Data["WorkspaceTaskReadable"] = taskReadable
		ctx.Data["WorkspaceTaskDenied"] = taskDenied
	}

	// 当前产品版本是否存在进行中的发版任务。
	hasActiveRelease, err := odm_service.HasActiveProductRelease(
		ctx,
		versionID,
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	ctx.Data["HasActiveRelease"] = hasActiveRelease

	workspaceTab := ctx.FormString("tab")
	if workspaceTab != "bom" {
		workspaceTab = "files"
	}
	ctx.Data["WorkspaceTab"] = workspaceTab

	// BOM 正式数据及待提交变更
	bomLines, err := odm_service.ListBOMLines(ctx, versionID, workspace.WorkspaceUUID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	bomPreview, err := odm_service.PreviewBOMChanges(ctx, versionID, workspace.WorkspaceUUID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	materials, _, err := odm_service.ListMaterialsForUser(
		ctx,
		ctx.Doer,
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

	workspaceItems, err := buildWorkspaceChangeItems(
		ctx,
		changes,
		bomPreview.Changes,
	)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}

	measurement, err := odm_service.MaterialMeasurementOptions(ctx, "", "")
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if workspaceTab == "bom" {
		cost, err := odm_service.GetWorkspaceBOMCost(ctx, bomLines)
		if err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
		ctx.Data["WorkspaceBOMCost"] = cost
		nav, _ := ctx.Data["MenuNav"].(*odm_service.Navigation)
		if nav != nil && nav.HasPerm("odm:product:bom-edit") && nav.HasPerm("odm:product:material-add") {
			categories, _, err := odm_service.ListCategories(ctx, odm_model.CategoryListOptions{Status: "enabled", Page: 1, PageSize: 1000})
			if err != nil {
				ctx.ServerErrorAuto(err)
				return
			}
			ctx.Data["BOMMaterialCategories"] = categories
		}
	}
	ctx.Data["MaterialMeasurements"] = measurement
	ctx.Data["BOMLines"] = bomLines
	ctx.Data["BOMRows"], ctx.Data["BOMPager"] = paginateList(ctx, "commit_workspace", "bom_page", bomLines)
	if workspaceTab == "bom" {
		if err := odm_service.AttachMaterialStockSummaries(ctx, ctx.Doer, materials); err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
	}
	ctx.Data["BOMMaterials"] = materials

	drafts, err := odm_service.WorkspaceMaterialDrafts(workspace)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	for _, draft := range drafts {
		workspaceItems = append(workspaceItems, WorkspaceChangeItem{Category: "material", Target: draft.Input.MaterialCode, Operation: "create", Description: draft.Input.MaterialName, CreatedAt: draft.CreatedAt, DraftUUID: draft.UUID})
	}
	ctx.Data["MaterialDrafts"] = drafts
	tasks, err := odm_service.ProductWorkbenchTasks(ctx, ctx.Doer, versionID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["LinkableTasks"] = tasks
	ctx.Data["MaterialChangeCount"] = len(drafts)
	ctx.Data["WorkspaceItems"] = workspaceItems
	ctx.Data["ChangeRows"], ctx.Data["ChangePager"] = paginateList(ctx, "commit_workspace", "change_page", workspaceItems)
	ctx.Data["FileChangeCount"] = len(changes)
	ctx.Data["BOMChangeCount"] = len(bomPreview.Changes)
	ctx.Data["ChangeCount"] = len(workspaceItems)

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
	ctx.Data["WorkspaceCurrentHead"] = commit.ID.String()
	ctx.Data["WorkspaceBaseStale"] = workspace.Status == odm_service.ODMWorkspaceStatusOpen && workspace.BaseCommitID != commit.ID.String()

	// 复用产品详情页已有的文件目录加载方法。
	loadProductDirectory(
		ctx,
		detail,
		currentVersion,
		gitRepo,
		commit,
		"",
		true, // Include the caller's pending workspace changes.
	)
	if ctx.Written() {
		return
	}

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

	expected, err := readWorkspaceExpectation(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(redirectURL)
		return
	}
	uploads := make([]odm_service.WorkspaceUploadInput, 0, len(fileHeaders))
	registered := false
	defer func() {
		if !registered {
			for _, item := range uploads {
				_ = repo.DeleteUploadByUUID(ctx, item.Upload.UUID)
			}
		}
	}()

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
			expected,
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

		uploads = append(uploads, odm_service.WorkspaceUploadInput{Upload: uploadRecord, Path: fileName, Operation: operation, Size: header.Size})
	}

	if err := odm_service.RegisterWorkspaceUploads(ctx, ctx.Doer, productID, versionID, uploads, expected); err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(redirectURL)
		return
	}
	registered = true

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

	expected, err := readWorkspaceExpectation(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(redirectURL)
		return
	}

	err = odm_service.RegisterWorkspaceDelete(
		ctx,
		ctx.Doer,
		productID,
		versionID,
		filePath,
		expected,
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

	expected, err := readWorkspaceExpectation(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(redirectURL)
		return
	}

	err = odm_service.RemoveWorkspaceChange(
		ctx,
		ctx.Doer,
		productID,
		versionID,
		filePath,
		expected,
	)
	if err != nil {
		ctx.Flash.Error("撤销变更失败：" + err.Error())
		ctx.Redirect(redirectURL)
		return
	}

	ctx.Flash.Success("已撤销该文件的待提交变更")
	ctx.Redirect(redirectURL)
}

// CommitForm redirects the legacy form URL to the single formal workspace entry.
func CommitForm(ctx *context.Context) {
	// T16: the workspace keeps its full width working layout without the side menu.
	hideSideMenu(ctx)
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")
	if productID <= 0 || versionID <= 0 {
		ctx.NotFound()
		return
	}
	ctx.Redirect(fmt.Sprintf(
		"%s/odm/products/%d/workspace?version_id=%d#workspace-commit-footer",
		setting.AppSubURL, productID, versionID,
	))
}

// CommitFormPost executes the ODM engineering file commit.
func CommitFormPost(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")

	title := strings.TrimSpace(ctx.FormString("title"))
	changeType := strings.TrimSpace(ctx.FormString("change_type"))
	reason := strings.TrimSpace(ctx.FormString("reason"))
	description := strings.TrimSpace(ctx.FormString("description"))

	if productID <= 0 || versionID <= 0 {
		ctx.NotFound()
		return
	}

	redirectURL := fmt.Sprintf(
		"%s/odm/products/%d/workspace?version_id=%d",
		setting.AppSubURL, productID, versionID,
	)

	if title == "" || changeType == "" || reason == "" {
		ctx.Flash.Error("变更标题、变更类型和变更原因不能为空")
		ctx.Redirect(
			fmt.Sprintf(
				"%s/odm/products/%d/commit?version_id=%d",
				setting.AppSubURL, productID, versionID,
			),
		)
		return
	}

	// Verify product repository permission.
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

	if !permission.CanWrite(unit_model.TypeCode) {
		ctx.NotFound()
		return
	}

	// Execute the actual Git commit.
	expected, err := readWorkspaceExpectation(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(redirectURL)
		return
	}

	commitSHA, err := odm_service.CommitODMWorkspace(
		ctx,
		ctx.Doer,
		productID,
		versionID,
		title,
		changeType,
		reason,
		description,
		expected,
	)
	if err != nil {
		if commitSHA != "" {
			ctx.Flash.Warning(
				"工程变更已提交，变更编号：" +
					commitSHA[:min(len(commitSHA), 10)] + "。但后续处理未完全成功：" + err.Error(),
			)
			ctx.Redirect(fmt.Sprintf(
				"%s/odm/products/%d/changes/%s?version_id=%d",
				setting.AppSubURL, productID, commitSHA, versionID,
			))
			return
		}

		ctx.Flash.Error("提交失败：" + err.Error())
		ctx.Redirect(redirectURL)
		return
	}

	ctx.Flash.Success(
		"工程资料提交成功，变更编号：" + commitSHA[:min(len(commitSHA), 10)],
	)

	ctx.Redirect(fmt.Sprintf(
		"%s/odm/products/%d/changes/%s?version_id=%d",
		setting.AppSubURL, productID, commitSHA, versionID,
	))
}

// ReprepareWorkspacePost explicitly confirms a new branch baseline while
// preserving the exact staged Workspace file and BOM content.
func ReprepareWorkspacePost(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")
	if productID <= 0 || versionID <= 0 {
		ctx.NotFound()
		return
	}
	redirectURL := fmt.Sprintf("%s/odm/products/%d/workspace?version_id=%d", setting.AppSubURL, productID, versionID)
	detail, err := odm_service.GetProductDetail(ctx, ctx.Doer, productID)
	if err != nil {
		if odm_service.IsErrProductNotExist(err) {
			ctx.NotFound()
			return
		}
		ctx.ServerErrorAuto(err)
		return
	}
	permission, err := access_model.GetIndividualUserRepoPermission(ctx, detail.Repository, ctx.Doer)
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
		if version.ID == versionID {
			versionExists = true
			break
		}
	}
	if !versionExists {
		ctx.NotFound()
		return
	}
	expected, err := readWorkspaceExpectation(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(redirectURL)
		return
	}
	newBase, err := odm_service.ReprepareODMWorkspaceBase(ctx, ctx.Doer, productID, versionID, expected)
	if err != nil {
		ctx.Flash.Warning("工作区基线重新准备失败，原暂存内容已保留：" + err.Error())
		ctx.Redirect(redirectURL)
		return
	}
	ctx.Flash.Success("工作区基线已更新为 " + newBase + "。原文件及 BOM 暂存内容均已保留，请检查变更后再提交。")
	ctx.Redirect(redirectURL)
}

// RecoverWorkspacePost resumes an interrupted ODM engineering commit.
func RecoverWorkspacePost(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")

	if productID <= 0 || versionID <= 0 {
		ctx.NotFound()
		return
	}

	redirectURL := fmt.Sprintf(
		"%s/odm/products/%d/workspace?version_id=%d",
		setting.AppSubURL,
		productID,
		versionID,
	)

	// 验证产品及仓库权限。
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

	// 验证版本属于当前产品。
	versionExists := false
	for _, version := range detail.Versions {
		if version.ID == versionID {
			versionExists = true
			break
		}
	}

	if !versionExists {
		ctx.NotFound()
		return
	}

	expected, err := readWorkspaceExpectation(ctx)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(redirectURL)
		return
	}

	commitSHA, err := odm_service.RecoverODMWorkspace(
		ctx,
		ctx.Doer,
		productID,
		versionID,
		expected,
	)
	if err != nil {
		if commitSHA != "" {
			ctx.Flash.Warning(
				"恢复尚未完成，变更编号：" + commitSHA + "。原因：" + err.Error(),
			)
		} else {
			ctx.Flash.Warning("工程变更恢复结果：" + err.Error())
		}

		ctx.Redirect(redirectURL)
		return
	}

	if commitSHA == "" {
		ctx.Flash.Success("工程变更工作区已恢复")
	} else {
		ctx.Flash.Success(
			"工程变更恢复成功，变更编号：" + commitSHA,
		)
	}

	ctx.Redirect(redirectURL)
}

func buildWorkspaceChangeItems(
	ctx stdcontext.Context,
	fileChanges []odm_service.CommitWorkspaceChange,
	bomChanges []*odm_model.BOMUpdateRecord,
) ([]WorkspaceChangeItem, error) {
	items := make([]WorkspaceChangeItem, 0, len(fileChanges)+len(bomChanges))

	for _, change := range fileChanges {
		description := ""

		switch change.Operation {
		case "create":
			description = "新增工程文件"
		case "update":
			description = "替换工程文件"
		case "delete":
			description = "删除工程文件"
		default:
			description = "工程文件变更"
		}

		items = append(items, WorkspaceChangeItem{
			Category:    "file",
			Target:      change.Path,
			Operation:   change.Operation,
			Description: fmt.Sprintf("%s，%d bytes", description, change.Size),
		})
	}

	for _, record := range bomChanges {
		data := record.AfterData
		if record.Operation == odm_model.BOMOperationDelete {
			data = record.BeforeData
		}

		var input odm_service.BOMLineInput
		if err := json.Unmarshal([]byte(data), &input); err != nil {
			return nil, fmt.Errorf("解析BOM变更记录%d失败: %w", record.ID, err)
		}

		material, err := odm_model.GetMaterialByID(ctx, input.MaterialID)
		if err != nil {
			return nil, fmt.Errorf("读取BOM物料失败: %w", err)
		}

		description := fmt.Sprintf(
			"%s；用量：%s %s",
			material.MaterialName,
			input.Quantity,
			input.Unit,
		)

		if input.EstimatedUnitPrice != "" {
			description += "；预估单价：" + input.EstimatedUnitPrice + " CNY / " + input.Unit
		}

		if input.Remark != "" {
			description += "；备注：" + input.Remark
		}

		items = append(items, WorkspaceChangeItem{
			Category:    "bom",
			Target:      material.MaterialCode,
			Operation:   record.Operation,
			Description: description,
			RecordID:    record.ID,
			CreatedAt:   record.CreatedAt,
		})
	}

	return items, nil
}

// Missing/malformed revision must not silently become valid revision zero.
func readWorkspaceExpectation(ctx *context.Context) (odm_service.WorkspaceExpectation, error) {
	revision, revisionErr := strconv.ParseInt(ctx.FormString("workspace_revision"), 10, 64)
	uuid := strings.TrimSpace(ctx.FormString("workspace_uuid"))
	workspaceID := int64(0)
	if rawID := strings.TrimSpace(ctx.FormString("workspace_id")); rawID != "" {
		parsedID, idErr := strconv.ParseInt(rawID, 10, 64)
		if idErr != nil || parsedID <= 0 {
			return odm_service.WorkspaceExpectation{}, fmt.Errorf("工作区ID无效，请刷新页面")
		}
		workspaceID = parsedID
	}
	if revisionErr != nil || revision < 0 || uuid == "" {
		return odm_service.WorkspaceExpectation{}, fmt.Errorf("缺少有效的工作区UUID或预期修订号，请刷新页面")
	}
	return odm_service.WorkspaceExpectation{ID: workspaceID, UUID: uuid, Revision: revision}, nil
}
