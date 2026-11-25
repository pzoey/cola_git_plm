// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// MenuAccessData publishes the menu codes the signed-in user may see, so the
// global navigation can hide the entries a role does not grant. It is a display
// concern only: every page keeps its own authorization, and a failed lookup
// falls back to showing the navigation instead of locking the user out of it.
//
// The key is always present, as a typed nil for anonymous visitors, so the
// navigation template can call it without a nil check of its own.
func MenuAccessData(ctx *context.Context) {
	var visibility *odm_service.MenuVisibility
	if ctx.Doer != nil && ctx.Doer.ID > 0 {
		visibility = odm_service.MenuVisibilityOf(ctx, ctx.Doer)
	}
	ctx.Data["MenuVisibility"] = visibility
}
