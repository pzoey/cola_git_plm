// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"

	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func ProductStartDevelopment(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")
	err := odm_service.StartProductDevelopment(ctx, ctx.Doer, productID)
	redirectProductEngineering(ctx, productID, versionID, err, "产品已进入开发，工程仓库已就绪")
}

func ProductSchemeConfirm(ctx *context.Context) {
	productID, schemeID := ctx.PathParamInt64("id"), ctx.PathParamInt64("version_id")
	err := odm_service.ConfirmProductScheme(ctx, ctx.Doer, productID, schemeID)
	redirectProductEngineering(ctx, productID, schemeID, err, "方案已确认，尚未创建工程分支")
}

func ProductSchemeStartDevelopment(ctx *context.Context) {
	productID, schemeID := ctx.PathParamInt64("id"), ctx.PathParamInt64("version_id")
	err := odm_service.StartSchemeDevelopment(ctx, ctx.Doer, productID, schemeID, ctx.FormInt64("source_version_id"))
	redirectProductEngineering(ctx, productID, schemeID, err, "方案已进入开发，并已绑定工程分支")
}

func redirectProductEngineering(ctx *context.Context, productID, schemeID int64, err error, success string) {
	if productID <= 0 || (err != nil && odm_service.IsErrProductNotExist(err)) {
		ctx.NotFound()
		return
	}
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success(success)
	}
	target := fmt.Sprintf("%s/odm/products/%d?tab=info", setting.AppSubURL, productID)
	if schemeID > 0 {
		target += fmt.Sprintf("&version_id=%d", schemeID)
	}
	ctx.Redirect(target)
}
