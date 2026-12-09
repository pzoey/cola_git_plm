// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"fmt"

	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func ProductStartDevelopment(ctx *context.Context) {
	productID := ctx.PathParamInt64("id")
	versionID := ctx.FormInt64("version_id")
	err := odm_service.StartProductDevelopment(ctx, ctx.Doer, productID)
	redirectProductEngineering(ctx, productID, versionID, err, "产品已进入开发", "未能开始产品开发")
}

func ProductSchemeConfirm(ctx *context.Context) {
	productID, schemeID := ctx.PathParamInt64("id"), ctx.PathParamInt64("version_id")
	err := odm_service.ConfirmProductScheme(ctx, ctx.Doer, productID, schemeID)
	redirectProductEngineering(ctx, productID, schemeID, err, "方案已确认，物料清单已锁定", "未能确认方案")
}

func ProductSchemeStartDevelopment(ctx *context.Context) {
	productID, schemeID := ctx.PathParamInt64("id"), ctx.PathParamInt64("version_id")
	err := odm_service.StartSchemeDevelopment(ctx, ctx.Doer, productID, schemeID, ctx.FormInt64("source_version_id"))
	redirectProductEngineering(ctx, productID, schemeID, err, "方案已进入开发，可以使用工程资料", "未能开始方案开发")
}

func redirectProductEngineering(ctx *context.Context, productID, schemeID int64, err error, success, failure string) {
	if productID <= 0 || (err != nil && odm_service.IsErrProductNotExist(err)) {
		ctx.NotFound()
		return
	}
	if err != nil {
		log.Warn("ODM product lifecycle action failed (product=%d scheme=%d): %v", productID, schemeID, err)
		ctx.Flash.Error(failure + "。请刷新页面确认当前状态后重试；若仍失败，请联系管理员。")
	} else {
		ctx.Flash.Success(success)
	}
	target := fmt.Sprintf("%s/odm/products/%d?tab=info", setting.AppSubURL, productID)
	if schemeID > 0 {
		target += fmt.Sprintf("&version_id=%d", schemeID)
	}
	ctx.Redirect(target)
}
