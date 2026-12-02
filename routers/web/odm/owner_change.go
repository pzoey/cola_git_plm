// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"
	"strconv"

	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// StaffSearch answers the person picker of the owner change dialog
// (odm/components/owner_picker). It lists only individual accounts that are
// active, allowed to sign in and still employed, with name and department.
// Every owner change route checks the chosen person again.
func StaffSearch(ctx *context.Context) {
	items, err := odm_service.SearchActiveStaff(ctx, ctx.FormTrim("q"), 0)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, map[string]any{"errorMessage": err.Error()})
		return
	}
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	ctx.JSON(http.StatusOK, map[string]any{"items": items})
}

// formOwnerID reads the person picked in the owner change dialog. A missing or
// malformed value becomes 0, which the services refuse with「请选择…」.
func formOwnerID(ctx *context.Context) int64 {
	id, err := strconv.ParseInt(ctx.FormTrim("owner_id"), 10, 64)
	if err != nil || id < 0 {
		return 0
	}
	return id
}

// LeadOwnerUpdate is the owner change dialog of the lead detail page. The
// route checks odm:lead:owner-change.
func LeadOwnerUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	if err := odm_service.SetLeadOwner(ctx, ctx.Doer, id, formOwnerID(ctx)); err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("线索负责人已更新")
	}
	ctx.Redirect(leadPath(id))
}

// ProjectOwnerUpdate is the owner change dialog of the opportunity detail
// page. keep_in_team is ticked by default: the previous owner stays in the
// team as a member; without it the previous owner leaves the team. The route
// checks odm:project:owner-change.
func ProjectOwnerUpdate(ctx *context.Context) {
	id := ctx.PathParamInt64("id")
	err := odm_service.ChangeProjectOwner(ctx, ctx.Doer, id, formOwnerID(ctx), ctx.FormString("keep_in_team") != "")
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else {
		ctx.Flash.Success("机会点负责人已更新")
	}
	projectRedirect(ctx, id, "")
}
