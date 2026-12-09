// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

func loadProductSchemeHistory(ctx *context.Context, versionID int64, pageSize int) bool {
	if id := ctx.FormInt64("snapshot_id"); id > 0 {
		snapshot, err := odm_service.GetSchemeSnapshot(ctx, ctx.Doer, versionID, id)
		if err != nil {
			if odm_service.IsErrProductNotExist(err) {
				ctx.NotFound()
			} else {
				ctx.ServerErrorAuto(err)
			}
			return false
		}
		ctx.Data["SchemeSnapshot"] = snapshot
		return true
	}
	total, err := odm_service.CountSchemeSnapshots(ctx, ctx.Doer, versionID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	if total == 0 {
		return true
	}
	pager := newListPager(ctx, "product_detail", "scheme_page", total, listPageNum(ctx, "scheme_page"), pageSize)
	items, err := odm_service.ListSchemeSnapshots(ctx, ctx.Doer, versionID, pager.Size, (pager.Current-1)*pager.Size)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return false
	}
	ctx.Data["SchemeHistory"] = items
	ctx.Data["SchemeHistoryPager"] = pager
	return true
}
