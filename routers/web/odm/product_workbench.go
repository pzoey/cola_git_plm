package odm

import (
	stdcontext "context"
	"encoding/json"
	"fmt"
	"net/http"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// isWorkspaceActionableStatus lists the statuses the workspace page can still
// edit, submit or recover.
func isWorkspaceActionableStatus(status string) bool {
	switch status {
	case odm_service.ODMWorkspaceStatusOpen,
		odm_service.ODMWorkspaceStatusCommitting,
		odm_service.ODMWorkspaceStatusRecoveryRequired:
		return true
	default:
		return false
	}
}

// isCurrentWorkspaceRound reports whether opening the version workspace would
// show exactly this record, without switching to or creating another round.
// It mirrors the read side of GetCommitWorkspaceForDisplay: the active slot
// first; otherwise the owner's single open draft. It never writes.
func isCurrentWorkspaceRound(ctx stdcontext.Context, doer *user_model.User, w *odm_model.CommitWorkspace, version *odm_model.ProductVersion) (bool, error) {
	if doer == nil || w == nil || version == nil {
		return false, nil
	}
	if w.ProductID != version.ProductID || w.ProductVersionID != version.ID {
		return false, nil
	}
	if w.OwnerUserID != doer.ID || !isWorkspaceActionableStatus(w.Status) {
		return false, nil
	}
	if odm_service.EnsureUserCanWriteProductVersion(ctx, doer, w.ProductID, w.ProductVersionID) != nil {
		return false, nil
	}
	if version.ActiveWorkspaceID != 0 {
		return version.ActiveWorkspaceID == w.ID, nil
	}
	if w.Status != odm_service.ODMWorkspaceStatusOpen {
		return false, nil
	}
	// Same condition as GetOrCreateCommitWorkspace.
	rows := make([]*odm_model.CommitWorkspace, 0, 2)
	if err := db.GetEngine(ctx).Cols("id").
		Where("product_version_id = ? AND owner_user_id = ? AND status = ?", version.ID, doer.ID, odm_service.ODMWorkspaceStatusOpen).
		Limit(2).Find(&rows); err != nil {
		return false, err
	}
	return len(rows) == 1 && rows[0].ID == w.ID, nil
}

func ProductWorkspaceHistory(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")
	if err := odm_service.EnsureCanReadProductVersionData(ctx, ctx.Doer, versionID); err != nil {
		ctx.NotFound()
		return
	}
	version, err := odm_model.GetProductVersionByID(ctx, versionID)
	if err != nil || version.ProductID != productID {
		ctx.NotFound()
		return
	}
	items, err := odm_service.ProductWorkspaceHistory(ctx, ctx.Doer, versionID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	product, err := odm_model.GetProductByID(ctx, productID)
	if err != nil {
		ctx.NotFound()
		return
	}
	if err := odm_service.EnsureUserCanReadProduct(ctx, ctx.Doer, product.ID); err != nil {
		ctx.NotFound()
		return
	}
	ctx.Data["Product"] = product
	ctx.Data["Title"] = "工程变更记录"
	ctx.Data["CurrentVersion"] = version
	ctx.Data["CurrentVersionID"] = versionID
	ctx.Data["ProductID"] = productID
	rows, pager := paginateList(ctx, "workspace_history", "page", items)
	ctx.Data["WorkspaceHistory"] = rows
	ctx.Data["ListPager"] = pager
	ctx.HTML(http.StatusOK, "odm/workspace_history")
}
func ProductWorkspaceDetail(ctx *context.Context) {
	w := new(odm_model.CommitWorkspace)
	ok, err := db.GetEngine(ctx).Where("id = ? AND product_id = ?", ctx.PathParamInt64("workspaceID"), ctx.PathParamInt64("id")).Get(w)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if !ok {
		ctx.NotFound()
		return
	}
	if err := odm_service.EnsureCanReadProductVersionData(ctx, ctx.Doer, w.ProductVersionID); err != nil {
		ctx.NotFound()
		return
	}
	items, err := odm_service.ProductWorkspaceHistory(ctx, ctx.Doer, w.ProductVersionID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	for _, item := range items {
		if item.Workspace != nil && item.Workspace.ID == w.ID {
			ctx.Data["Change"] = item
			break
		}
	}
	// 页壳只读取产品和配置版本做面包屑与返回路径；读取失败按记录不存在处理。
	product, err := odm_model.GetProductByID(ctx, w.ProductID)
	if err != nil {
		ctx.NotFound()
		return
	}
	version, err := odm_model.GetProductVersionByID(ctx, w.ProductVersionID)
	if err != nil || version.ProductID != w.ProductID {
		ctx.NotFound()
		return
	}
	ctx.Data["Product"] = product
	ctx.Data["CurrentVersion"] = version
	ctx.Data["CurrentVersionID"] = version.ID
	ctx.Data["WorkspaceCode"] = fmt.Sprintf("EC-%06d", w.ID)
	ctx.Data["WorkspaceStatusLabel"] = odm_service.WorkspaceStatusLabel(w.Status)
	files := make([]odm_service.CommitWorkspaceChange, 0)
	if w.ChangesJSON != "" {
		if err := json.Unmarshal([]byte(w.ChangesJSON), &files); err != nil {
			ctx.ServerErrorAuto(err)
			return
		}
	}
	drafts, err := odm_service.WorkspaceMaterialDrafts(w)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	bom := make([]*odm_model.BOMUpdateRecord, 0)
	if err := db.GetEngine(ctx).Where("workspace_uuid = ? AND product_version_id = ?", w.WorkspaceUUID, w.ProductVersionID).Asc("id").Find(&bom); err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "工程变更记录详情"
	ctx.Data["Workspace"] = w
	ctx.Data["MaterialDrafts"] = drafts
	ctx.Data["FileChanges"] = files
	ctx.Data["BOMChanges"] = bom
	ctx.Data["FileRows"], ctx.Data["FilePager"] = paginateList(ctx, "workspace_detail", "file_page", files)
	ctx.Data["BOMRows"], ctx.Data["BOMPager"] = paginateList(ctx, "workspace_detail", "bom_page", bom)
	ctx.Data["DraftRows"], ctx.Data["DraftPager"] = paginateList(ctx, "workspace_detail", "draft_page", drafts)
	ctx.Data["CanEditWorkspace"] = ctx.Doer.ID == w.OwnerUserID && odm_service.EnsureUserCanWriteProductVersion(ctx, ctx.Doer, w.ProductID, w.ProductVersionID) == nil
	// 「进入工作区」只在确认打开的就是这一轮、且仍可办理时显示。
	canEnter, err := isCurrentWorkspaceRound(ctx, ctx.Doer, w, version)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["CanEnterWorkspace"] = canEnter
	ctx.HTML(http.StatusOK, "odm/workspace_detail")
}
