package odm

import (
	"encoding/json"
	"fmt"
	"net/http"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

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
	page := max(ctx.FormInt("page"), 1)
	start := min((page-1)*20, len(items))
	end := min(start+20, len(items))
	ctx.Data["WorkspaceHistory"] = items[start:end]
	ctx.Data["Page"] = context.NewPagerBuilder(ctx).TotalCount(int64(len(items))).PerPageLimit(20).CurPage(page).Build()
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
	ctx.Data["CanEditWorkspace"] = ctx.Doer.ID == w.OwnerUserID && odm_service.EnsureUserCanWriteProductVersion(ctx, ctx.Doer, w.ProductID, w.ProductVersionID) == nil
	ctx.HTML(http.StatusOK, "odm/workspace_detail")
}
