// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package organization

import (
	"net/http"
	"strconv"

	"gitea.dev/modules/util"
	"gitea.dev/modules/web"
	"gitea.dev/services/context"
	"gitea.dev/services/odm"
)

func invalidDingTalkQuery() error { return util.NewInvalidArgumentErrorf("钉钉请求参数无效") }

// RegisterDingTalk must be mounted inside the site's administrator middleware.
func RegisterDingTalk(m *web.Router, wrap func(func(*context.Base)) any) {
	m.Get("/settings", wrap(dingTalkSettings))
	m.Post("/settings", wrap(dingTalkSaveSettings))
	m.Post("/test", wrap(dingTalkTest))
	m.Post("/sync", wrap(dingTalkSync))
	m.Get("/logs", wrap(dingTalkLogs))
	m.Get("/people", wrap(dingTalkPeople))
	m.Get("/people/{id}", wrap(dingTalkPerson))
	m.Post("/people/{id}/binding", wrap(dingTalkBind))
}

func dingTalkSettings(ctx *context.Base) {
	result, err := odm.GetDingTalkSettings(ctx)
	respond(ctx, http.StatusOK, result, err)
}

// Base does not carry the signed-in user; the administrator routes retain it in the web context.
func dingTalkActorID(ctx *context.Base) (int64, bool) {
	webCtx := context.GetWebContext(ctx)
	if webCtx == nil || webCtx.Doer == nil {
		ctx.JSON(http.StatusUnauthorized, map[string]string{"message": "请先登录管理员账号"})
		return 0, false
	}
	return webCtx.Doer.ID, true
}

func dingTalkSaveSettings(ctx *context.Base) {
	actorID, ok := dingTalkActorID(ctx)
	if !ok {
		return
	}
	var input odm.DingTalkSettingsInput
	if !parseBody(ctx, &input) {
		return
	}
	if err := odm.SaveDingTalkSettings(ctx, input); err != nil {
		respond(ctx, 0, nil, err)
		return
	}
	var batchID int64
	var syncMessage string
	if input.Enabled {
		var err error
		batchID, err = odm.StartDingTalkSync(ctx, "configuration", actorID)
		if err != nil {
			syncMessage = "配置已保存，自动启动同步失败，请点击手动同步并查看记录"
		}
	}
	respond(ctx, http.StatusOK, map[string]any{"saved": true, "batch_id": batchID, "message": syncMessage}, nil)
}

func dingTalkTest(ctx *context.Base) {
	result, err := odm.TestDingTalkConnection(ctx)
	respond(ctx, http.StatusOK, result, err)
}

func dingTalkSync(ctx *context.Base) {
	actorID, ok := dingTalkActorID(ctx)
	if !ok {
		return
	}
	id, err := odm.StartDingTalkSync(ctx, "manual", actorID)
	respond(ctx, http.StatusAccepted, map[string]int64{"batch_id": id}, err)
}

func dingTalkLogs(ctx *context.Base) {
	page := 1
	if value := ctx.Req.URL.Query().Get("page"); value != "" {
		var err error
		page, err = strconv.Atoi(value)
		if err != nil || page < 1 {
			respond(ctx, 0, nil, invalidDingTalkQuery())
			return
		}
	}
	result, err := odm.DingTalkSyncLogs(ctx, page)
	respond(ctx, http.StatusOK, result, err)
}

func dingTalkPeople(ctx *context.Base) {
	q := ctx.Req.URL.Query()
	opts := odm.OrganizationPeopleOptions{Keyword: q.Get("q"), EmploymentStatus: q.Get("employment_status")}
	var err error
	if value := q.Get("department_id"); value != "" {
		opts.DepartmentID, err = strconv.ParseInt(value, 10, 64)
		if err != nil {
			respond(ctx, 0, nil, invalidDingTalkQuery())
			return
		}
	}
	if value := q.Get("page"); value != "" {
		opts.Page, err = strconv.Atoi(value)
		if err != nil || opts.Page < 1 {
			respond(ctx, 0, nil, invalidDingTalkQuery())
			return
		}
	}
	for key, target := range map[string]*bool{"descendants": &opts.Descendants, "unassigned": &opts.Unassigned} {
		if value := q.Get(key); value != "" {
			*target, err = strconv.ParseBool(value)
			if err != nil {
				respond(ctx, 0, nil, invalidDingTalkQuery())
				return
			}
		}
	}
	result, err := odm.ListDingTalkPeople(ctx, opts)
	respond(ctx, http.StatusOK, result, err)
}

func dingTalkPerson(ctx *context.Base) {
	if id, ok := pathID(ctx); ok {
		result, err := odm.GetDingTalkPerson(ctx, id)
		respond(ctx, http.StatusOK, result, err)
	}
}

func dingTalkBind(ctx *context.Base) {
	id, ok := pathID(ctx)
	var input struct { UserID *int64 `json:"user_id"` }
	if !ok || !parseBody(ctx, &input) {
		return
	}
	if input.UserID == nil {
		respond(ctx, 0, nil, invalidDingTalkQuery())
		return
	}
	respond(ctx, http.StatusNoContent, nil, odm.BindDingTalkPerson(ctx, id, *input.UserID))
}
