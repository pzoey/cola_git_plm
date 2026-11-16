package odm

import (
	"fmt"

	odm_model "gitea.dev/models/odm"
	access_model "gitea.dev/models/perm/access"
	unit_model "gitea.dev/models/unit"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func releaseRedirect(
	ctx *context.Context,
	productID int64,
	versionID int64,
) {
	ctx.Redirect(fmt.Sprintf(
		"%s/odm/products/%d?tab=releases&version_id=%d",
		setting.AppSubURL,
		productID,
		versionID,
	))
}

func checkReleasePermission(
	ctx *context.Context,
	productID int64,
	versionID int64,
) error {
	if productID <= 0 || versionID <= 0 {
		return fmt.Errorf("产品或版本参数无效")
	}

	detail, err := odm_service.GetProductDetail(ctx, ctx.Doer, productID)
	if err != nil {
		return err
	}

	permission, err := access_model.GetIndividualUserRepoPermission(
		ctx,
		detail.Repository,
		ctx.Doer,
	)
	if err != nil {
		return err
	}

	if !permission.CanWrite(unit_model.TypeCode) {
		return fmt.Errorf("没有产品工程写权限")
	}

	for _, version := range detail.Versions {
		if version.ID == versionID {
			return nil
		}
	}

	return fmt.Errorf("产品版本不存在")
}

// ProductReleaseCreate creates a release approval task.
func ProductReleaseCreate(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")
	tagName := ctx.FormTrim("tag_name")

	if err := checkReleasePermission(
		ctx, productID, versionID,
	); err != nil {
		ctx.Flash.Error(err.Error())
		releaseRedirect(ctx, productID, versionID)
		return
	}

	_, err := odm_service.CreateProductRelease(
		ctx,
		productID,
		versionID,
		tagName,
		ctx.Doer.ID,
	)
	if err != nil {
		ctx.Flash.Error(err.Error())
		releaseRedirect(ctx, productID, versionID)
		return
	}

	ctx.Flash.Success("发版任务已创建，等待审批")
	releaseRedirect(ctx, productID, versionID)
}

// ProductReleaseApprove approves a release and creates its Git tag.
func ProductReleaseApprove(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	releaseID := ctx.PathParamInt64("release_id")

	release, err := odm_service.GetProductReleaseByID(ctx, releaseID)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + "/odm/products")
		return
	}

	if err := checkReleasePermission(
		ctx, productID, release.ProductVersionID,
	); err != nil {
		ctx.Flash.Error(err.Error())
		releaseRedirect(ctx, productID, release.ProductVersionID)
		return
	}

	if err := odm_service.ApproveProductRelease(
		ctx,
		releaseID,
		ctx.Doer.ID,
	); err != nil {
		ctx.Flash.Error(err.Error())
		releaseRedirect(ctx, productID, release.ProductVersionID)
		return
	}

	ctx.Flash.Success("发版审批通过，Git Tag 已创建")
	releaseRedirect(ctx, productID, release.ProductVersionID)
}

// ProductReleaseReject rejects and withdraws a release task.
func ProductReleaseReject(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	releaseID := ctx.PathParamInt64("release_id")

	release, err := odm_service.GetProductReleaseByID(ctx, releaseID)
	if err != nil {
		ctx.Flash.Error(err.Error())
		ctx.Redirect(setting.AppSubURL + "/odm/products")
		return
	}

	if err := checkReleasePermission(
		ctx, productID, release.ProductVersionID,
	); err != nil {
		ctx.Flash.Error(err.Error())
		releaseRedirect(ctx, productID, release.ProductVersionID)
		return
	}

	if err := odm_service.RejectProductRelease(
		ctx,
		releaseID,
	); err != nil {
		ctx.Flash.Error(err.Error())
		releaseRedirect(ctx, productID, release.ProductVersionID)
		return
	}

	ctx.Flash.Success("发版审批已拒绝，产品版本已解除锁定")
	releaseRedirect(ctx, productID, release.ProductVersionID)
}

// Keep the model import explicit for compile-time consistency.
var _ *odm_model.ProductRelease
