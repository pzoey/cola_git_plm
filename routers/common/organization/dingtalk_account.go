// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package organization

import (
	"net/http"
	"strconv"

	"gitea.dev/services/context"
	"gitea.dev/services/odm"
)

// These routes are mounted only in the account-administration group.
func organizationDingTalkBinding(ctx *context.Base) {
	if id, ok := pathID(ctx); ok {
		binding, err := odm.GetOrganizationDingTalkBinding(ctx, id)
		respond(ctx, http.StatusOK, map[string]any{"binding": binding}, err)
	}
}

func organizationDingTalkCandidates(ctx *context.Base) {
	id, ok := pathID(ctx)
	if !ok {
		return
	}
	q := ctx.Req.URL.Query()
	page := 1
	if value := q.Get("page"); value != "" {
		var err error
		page, err = strconv.Atoi(value)
		if err != nil || page < 1 {
			respond(ctx, 0, nil, invalidDingTalkQuery())
			return
		}
	}
	result, err := odm.ListOrganizationDingTalkCandidates(ctx, id, q.Get("q"), page)
	respond(ctx, http.StatusOK, result, err)
}

func organizationDingTalkBind(ctx *context.Base) {
	id, ok := pathID(ctx)
	var input struct {
		EmployeeID *int64 `json:"employee_id"`
	}
	if !ok || !parseBody(ctx, &input) {
		return
	}
	if input.EmployeeID == nil {
		respond(ctx, 0, nil, invalidDingTalkQuery())
		return
	}
	respond(ctx, http.StatusNoContent, nil, odm.BindOrganizationDingTalk(ctx, id, *input.EmployeeID))
}
