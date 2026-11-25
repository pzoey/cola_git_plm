// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package organization

import (
	"net/http"
	"strconv"

	user_model "gitea.dev/models/user"
	"gitea.dev/modules/web"
	"gitea.dev/modules/web/middleware"
	"gitea.dev/services/context"
	"gitea.dev/services/odm"
)

// These routes are registered only on the CSRF-protected administrator Web group.
// Check the signed-in actor again here and in the service, before reading inputs.
func registerAccountManagement(m *web.Router, wrap func(func(*context.Base)) any) {
	secure := func(handler func(*context.Base, *user_model.User)) any {
		return wrap(func(ctx *context.Base) {
			ctx.Resp.Header().Set("Cache-Control", "no-store")
			actor, _ := ctx.Data[middleware.ContextDataKeySignedUser].(*user_model.User)
			if actor == nil || actor.ID <= 0 || !actor.IsActive || actor.ProhibitLogin || !user_model.DoerIsSiteAdminFullAccess(actor) {
				respond(ctx, 0, nil, odm.ErrOrganizationAdminRequired)
				return
			}
			handler(ctx, actor)
		})
	}
	m.Get("/organization/users/{id}/tokens", secure(listAccountTokens))
	m.Post("/organization/users/{id}/tokens", secure(createAccountToken))
	m.Delete("/organization/users/{id}/tokens/{tokenID}", secure(revokeAccountToken))
	m.Get("/organization/digital-employees", secure(listDigitalEmployees))
	m.Get("/organization/users/{id}/digital-employee", secure(getDigitalEmployee))
	m.Patch("/organization/users/{id}/digital-employee", secure(saveDigitalEmployee))
}

func accountPagination(ctx *context.Base) (int, int, bool) {
	values := []int{1, 20}
	for i, key := range []string{"page", "limit"} {
		if raw := ctx.Req.URL.Query().Get(key); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil || value <= 0 || key == "page" && value > 100000 || key == "limit" && value > 100 {
				ctx.JSON(http.StatusUnprocessableEntity, map[string]string{"message": "分页参数无效"})
				return 0, 0, false
			}
			values[i] = value
		}
	}
	return values[0], values[1], true
}

func listAccountTokens(ctx *context.Base, actor *user_model.User) {
	id, ok := pathID(ctx)
	page, limit, valid := 0, 0, false
	if ok {
		page, limit, valid = accountPagination(ctx)
	}
	if !ok || !valid {
		return
	}
	result, err := odm.ListOrganizationTokens(ctx, actor, id, page, limit)
	if err == nil {
		ctx.SetTotalCountHeader(result.Total)
	}
	respond(ctx, http.StatusOK, result, err)
}

func createAccountToken(ctx *context.Base, actor *user_model.User) {
	id, ok := pathID(ctx)
	var input struct {
		Name string `json:"name"`
	}
	if ok && parseBody(ctx, &input) {
		result, err := odm.CreateOrganizationToken(ctx, actor, id, input.Name)
		respond(ctx, http.StatusCreated, result, err)
	}
}

func revokeAccountToken(ctx *context.Base, actor *user_model.User) {
	if id, ok := pathID(ctx); ok {
		respond(ctx, http.StatusNoContent, nil, odm.RevokeOrganizationToken(ctx, actor, id, ctx.PathParamInt64("tokenID")))
	}
}

func listDigitalEmployees(ctx *context.Base, actor *user_model.User) {
	page, limit, ok := accountPagination(ctx)
	if !ok {
		return
	}
	result, err := odm.ListDigitalEmployees(ctx, actor, ctx.Req.URL.Query().Get("q"), page, limit)
	if err == nil {
		ctx.SetTotalCountHeader(result.Total)
	}
	respond(ctx, http.StatusOK, result, err)
}

func getDigitalEmployee(ctx *context.Base, actor *user_model.User) {
	if id, ok := pathID(ctx); ok {
		result, err := odm.GetDigitalEmployee(ctx, actor, id)
		respond(ctx, http.StatusOK, result, err)
	}
}

func saveDigitalEmployee(ctx *context.Base, actor *user_model.User) {
	id, ok := pathID(ctx)
	var input odm.DigitalEmployeeInput
	if ok && parseBody(ctx, &input) {
		result, err := odm.SaveDigitalEmployee(ctx, actor, id, input)
		respond(ctx, http.StatusOK, result, err)
	}
}
