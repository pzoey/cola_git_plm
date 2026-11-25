// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package admin

import (
	"net/http"

	"gitea.dev/services/context"
)

func ODMOrganization(ctx *context.Context) {
	ctx.Data["Title"] = "组织架构"
	ctx.Data["PageIsAdminODMOrganization"] = true
	ctx.HTML(http.StatusOK, "admin/odm/organization")
}

func ODMDingTalk(ctx *context.Context) {
	ctx.Data["Title"] = "钉钉集成"
	ctx.Data["PageIsAdminDingTalk"] = true
	ctx.HTML(http.StatusOK, "admin/odm/dingtalk")
}

