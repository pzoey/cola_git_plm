// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"

	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func redirectProductCostTab(ctx *context.Context, productID, versionID int64) {
	ctx.Redirect(setting.AppSubURL + fmt.Sprintf("/odm/products/%d?tab=cost&version_id=%d", productID, versionID))
}

// ProductPriceTierAdd adds a MOQ price tier (MOQ + target gross margin) to a
// product version. The sale price is calculated, never entered.
func ProductPriceTierAdd(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.PathParamInt64("version_id")
	err := odm_service.AddProductPriceTier(ctx, ctx.Doer, productID, versionID, ctx.FormString("moq"), ctx.FormString("target_margin_percent"))
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("价格档已添加，售价由系统按成本和目标毛利率计算。")
	}
	redirectProductCostTab(ctx, productID, versionID)
}

// ProductPriceTierDelete removes one MOQ price tier of a product version.
func ProductPriceTierDelete(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.PathParamInt64("version_id")
	err := odm_service.DeleteProductPriceTier(ctx, ctx.Doer, productID, versionID, ctx.PathParamInt64("tier_id"))
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("价格档已删除。")
	}
	redirectProductCostTab(ctx, productID, versionID)
}
