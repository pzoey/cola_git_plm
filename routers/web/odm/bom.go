package odm

import (
	"net/http"
	"strconv"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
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
	expected, err := readWorkspaceExpectation(ctx)
	if err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}

	input := odm_service.BOMLineInput{
		MaterialID: ctx.FormInt64("material_id"),
		Quantity:   ctx.FormTrim("quantity"),
		Unit:       ctx.FormTrim("unit"),
		Remark:     ctx.FormTrim("remark"),
		EstimatedUnitPrice: ctx.FormTrim("estimated_unit_price"),
	}

	if ctx.FormTrim("material_mode") == "new" {
		if err := ctx.Req.ParseForm(); err != nil {
			bomRedirectError(ctx, productID, versionID, err)
			return
		}
		material := odm_service.MaterialInput{
			MaterialCode: ctx.FormTrim("new_material_code"),
			MaterialName: ctx.FormTrim("new_material_name"),
			CategoryID: ctx.FormInt64("new_material_category"),
			Specification: ctx.FormTrim("new_material_specification"),
			Unit: input.Unit,
			ExtForm: ctx.Req.PostForm,
		}
		if err := odm_service.CreateBOMLineWithNewMaterial(ctx, versionID, ctx.Doer, input, material, expected); err != nil {
			bomRedirectError(ctx, productID, versionID, err)
			return
		}
		bomRedirectSuccess(ctx, productID, versionID, "物料已入库（未询价），BOM 新增变更已暂存")
		return
	}
	if err := odm_service.CreateBOMLineChange(ctx, versionID, ctx.Doer.ID, input, expected); err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}
	bomRedirectSuccess(ctx, productID, versionID, "BOM新增变更已暂存")
}

// BOMMaterialFields renders the selected category's material schema in the BOM dialog.
func BOMMaterialFields(ctx *context.Context) {
	productID, versionID := ctx.PathParamInt64("id"), ctx.FormInt64("version_id")
	if err := checkBOMVersion(ctx, productID, versionID); err != nil {
		ctx.NotFound()
		return
	}
	categoryID := ctx.FormInt64("category_id")
	category, err := odm_model.GetCategoryByID(ctx, categoryID)
	if err != nil || category.Status != "enabled" {
		ctx.NotFound()
		return
	}
	section, err := odm_service.MaterialExtForm(ctx, nil, categoryID, nil, nil)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if section != nil && section.LoadError != "" {
		ctx.PlainText(http.StatusInternalServerError, "无法加载分类字段")
		return
	}
	ctx.Data["BOMMaterialExtSection"] = section
	ctx.HTML(http.StatusOK, "odm/bom_material_fields")
}

func BOMUpdate(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	bomID := ctx.PathParamInt64("bom_id")
	versionID := ctx.FormInt64("version_id")

	if err := checkBOMVersion(ctx, productID, versionID); err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}
	expected, err := readWorkspaceExpectation(ctx)
	if err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}

	input := odm_service.BOMLineInput{
		MaterialID: ctx.FormInt64("material_id"),
		Quantity:   ctx.FormTrim("quantity"),
		Unit:       ctx.FormTrim("unit"),
		Remark:     ctx.FormTrim("remark"),
		EstimatedUnitPrice: ctx.FormTrim("estimated_unit_price"),
	}

	if err := odm_service.UpdateBOMLineChange(
		ctx, versionID, bomID, ctx.Doer.ID, input, expected,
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
	expected, err := readWorkspaceExpectation(ctx)
	if err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}

	if err := odm_service.DeleteBOMLineChange(
		ctx, versionID, bomID, ctx.Doer.ID, expected,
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
	expected, err := readWorkspaceExpectation(ctx)
	if err != nil {
		bomRedirectError(ctx, productID, versionID, err)
		return
	}

	if err := odm_service.CancelBOMLineChange(
		ctx, versionID, recordID, ctx.Doer.ID, expected,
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

	// The opportunity team is the business authorization source; repository write permission is not a substitute.
	if err := odm_service.EnsureUserCanWriteProductVersion(ctx, ctx.Doer, productID, versionID); err != nil {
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
	ctx.Flash.Success(message)
	ctx.Redirect(bomURL(productID, versionID))
}

func bomURL(productID int64, versionID int64) string {
	return setting.AppSubURL +
		"/odm/products/" + strconv.FormatInt(productID, 10) +
		"/workspace?version_id=" + strconv.FormatInt(versionID, 10) +
		"&tab=bom"
}
