package odm

import (
	"net/http"
	"strconv"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	access_model "gitea.dev/models/perm/access"
	unit_model "gitea.dev/models/unit"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func BOMCreate(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")

	if err := checkBOMVersion(ctx, productID, versionID); err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}

	input := odm_service.BOMLineInput{
		MaterialID: ctx.FormInt64("material_id"),
		Quantity:   ctx.FormTrim("quantity"),
		Unit:       ctx.FormTrim("unit"),
		Remark:     ctx.FormTrim("remark"),
	}

	if err := odm_service.CreateBOMLineChange(
		ctx, versionID, ctx.Doer.ID, input,
	); err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}

	bomRedirectSuccess(ctx, productID, versionID, "BOM新增变更已暂存")
}

func BOMUpdate(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	bomID := ctx.PathParamInt64("bom_id")
	versionID := ctx.FormInt64("version_id")

	if err := checkBOMVersion(ctx, productID, versionID); err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}

	input := odm_service.BOMLineInput{
		MaterialID: ctx.FormInt64("material_id"),
		Quantity:   ctx.FormTrim("quantity"),
		Unit:       ctx.FormTrim("unit"),
		Remark:     ctx.FormTrim("remark"),
	}

	if err := odm_service.UpdateBOMLineChange(
		ctx, versionID, bomID, ctx.Doer.ID, input,
	); err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}

	bomRedirectSuccess(ctx, productID, versionID, "BOM修改变更已暂存")
}

func BOMDelete(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	bomID := ctx.PathParamInt64("bom_id")
	versionID := ctx.FormInt64("version_id")

	if err := checkBOMVersion(ctx, productID, versionID); err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}

	if err := odm_service.DeleteBOMLineChange(
		ctx, versionID, bomID, ctx.Doer.ID,
	); err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}

	bomRedirectSuccess(ctx, productID, versionID, "BOM删除变更已暂存")
}

func BOMChangeCancel(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	recordID := ctx.PathParamInt64("record_id")
	versionID := ctx.FormInt64("version_id")

	if err := checkBOMVersion(ctx, productID, versionID); err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}

	if err := odm_service.CancelBOMLineChange(
		ctx, recordID, ctx.Doer.ID,
	); err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}

	bomRedirectSuccess(ctx, productID, versionID, "待提交变更已撤销")
}

func checkBOMVersion(
	ctx *context.Context,
	productID int64,
	versionID int64,
) error {
	if productID <= 0 || versionID <= 0 {
		return http.ErrNoLocation
	}

	// 1. 验证产品版本归属。
	version := new(odm_model.ProductVersion)
	has, err := db.GetEngine(ctx).
		ID(versionID).
		Get(version)
	if err != nil {
		return err
	}
	if !has || version.ProductID != productID {
		return http.ErrNoLocation
	}

	// 2. 获取产品及其关联仓库。
	detail, err := odm_service.GetProductDetail(ctx, productID)
	if err != nil {
		return err
	}

	// 3. 验证当前用户的仓库写权限。
	permission, err := access_model.GetIndividualUserRepoPermission(
		ctx,
		detail.Repository,
		ctx.Doer,
	)
	if err != nil {
		return err
	}

	if !permission.CanWrite(unit_model.TypeCode) {
		return http.ErrNoLocation
	}

	return nil
}

func bomRedirectError(
	ctx *context.Context,
	productID int64,
	versionID int64,
	err error,
) {
	ctx.Flash.Error(err.Error(), true)
	ctx.Redirect(bomURL(productID, versionID))
}

func bomRedirectSuccess(
	ctx *context.Context,
	productID int64,
	versionID int64,
	message string,
) {
	active, err := odm_service.HasActiveProductRelease(
		ctx,
		versionID,
	)

	if err == nil && active {
		message += "；已有发版任务进行中，本次变更未纳入当前发版"
	}

	ctx.Flash.Success(message)
	ctx.Redirect(bomURL(productID, versionID))
}

func bomURL(productID int64, versionID int64) string {
	return setting.AppSubURL +
		"/odm/products/" + strconv.FormatInt(productID, 10) +
		"/workspace?version_id=" + strconv.FormatInt(versionID, 10) +
		"&tab=bom"
}
