// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package organization

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	"gitea.dev/modules/log"
	"gitea.dev/modules/util"
	"gitea.dev/modules/web"
	"gitea.dev/services/context"
	"gitea.dev/services/odm"
)

const maxOrganizationBody = 64 << 10

// Register attaches the shared routes to a group whose middleware requires a site administrator.
func Register(m *web.Router, wrap func(func(*context.Base)) any, accounts bool) {
	m.Get("/departments", wrap(departmentTree))
	m.Get("/departments/{id}", wrap(departmentDetail))
	m.Post("/departments", wrap(createDepartment))
	m.Patch("/departments/{id}", wrap(editDepartment))
	m.Delete("/departments/{id}", wrap(deleteDepartment))
	m.Get("/organization/users", wrap(people))
	m.Get("/organization/users/{id}", wrap(person))
	m.Patch("/organization/users/{id}", wrap(editPerson))
	m.Post("/organization/users/batch-department", wrap(movePeople))
	m.Get("/organization/candidates", wrap(candidates))
	if accounts {
		registerAccountManagement(m, wrap)
		m.Get("/organization/users/{id}/dingtalk", wrap(organizationDingTalkBinding))
		m.Get("/organization/users/{id}/dingtalk/candidates", wrap(organizationDingTalkCandidates))
		m.Post("/organization/users/{id}/dingtalk", wrap(organizationDingTalkBind))
		m.Post("/organization/users", wrap(createAccount))
		m.Patch("/organization/users/{id}/account", wrap(editAccount))
	}
}

func respond(ctx *context.Base, status int, value any, err error) {
	ctx.Resp.Header().Set("Cache-Control", "no-store")
	if err == nil {
		if status == http.StatusNoContent {
			ctx.Status(status)
		} else {
			ctx.JSON(status, value)
		}
		return
	}
	message := err.Error()
	switch {
	case errors.Is(err, odm.ErrOrganizationAdminRequired):
		status = http.StatusForbidden
	case errors.Is(err, util.ErrInvalidArgument):
		status = http.StatusUnprocessableEntity
	case errors.Is(err, util.ErrNotExist):
		status = http.StatusNotFound
	case errors.Is(err, util.ErrAlreadyExist):
		status = http.StatusConflict
	default:
		log.Error("Organization management: %v", err)
		status = http.StatusInternalServerError
		message = "组织架构操作失败"
	}
	ctx.JSON(status, map[string]string{"message": message})
}

func parseBody(ctx *context.Base, input any) bool {
	mediaType, _, _ := mime.ParseMediaType(ctx.Req.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		ctx.JSON(http.StatusUnsupportedMediaType, map[string]string{"message": "请求必须为 JSON"})
		return false
	}
	reader := http.MaxBytesReader(ctx.Resp, ctx.Req.Body, maxOrganizationBody)
	defer reader.Close()
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(input); err != nil || decoder.Decode(new(any)) != io.EOF {
		ctx.JSON(http.StatusBadRequest, map[string]string{"message": "JSON 请求格式无效"})
		return false
	}
	return true
}

func pathID(ctx *context.Base) (int64, bool) {
	id := ctx.PathParamInt64("id")
	if id <= 0 {
		respond(ctx, 0, nil, util.NewInvalidArgumentErrorf("无效的 ID"))
		return 0, false
	}
	return id, true
}

func departmentTree(ctx *context.Base) {
	result, err := odm.DepartmentTree(ctx)
	respond(ctx, http.StatusOK, result, err)
}

func departmentDetail(ctx *context.Base) {
	if id, ok := pathID(ctx); ok {
		result, err := odm.GetDepartmentInfo(ctx, id)
		respond(ctx, http.StatusOK, result, err)
	}
}

func createDepartment(ctx *context.Base) {
	var input odm.DepartmentInput
	if parseBody(ctx, &input) {
		result, err := odm.SaveDepartment(ctx, 0, input)
		respond(ctx, http.StatusCreated, result, err)
	}
}

func editDepartment(ctx *context.Base) {
	id, ok := pathID(ctx)
	var input odm.DepartmentInput
	if ok && parseBody(ctx, &input) {
		result, err := odm.SaveDepartment(ctx, id, input)
		respond(ctx, http.StatusOK, result, err)
	}
}

func deleteDepartment(ctx *context.Base) {
	if id, ok := pathID(ctx); ok {
		respond(ctx, http.StatusNoContent, nil, odm.DeleteDepartment(ctx, id))
	}
}

func listPeople(ctx *context.Base, candidatesOnly bool) {
	query := ctx.Req.URL.Query()
	opts := odm.OrganizationPeopleOptions{Keyword: query.Get("q"), EmploymentStatus: query.Get("employment_status"), CandidatesOnly: candidatesOnly}
	for key, target := range map[string]*bool{"descendants": &opts.Descendants, "unassigned": &opts.Unassigned, "personnel_only": &opts.PersonnelOnly} {
		if query.Has(key) {
			value, err := strconv.ParseBool(query.Get(key))
			if err != nil {
				respond(ctx, 0, nil, util.NewInvalidArgumentErrorf("参数 %s 必须为布尔值", key))
				return
			}
			*target = value
		}
	}
	for key, target := range map[string]*int{"page": &opts.Page, "limit": &opts.Limit} {
		if query.Has(key) {
			value, err := strconv.Atoi(query.Get(key))
			if err != nil || value <= 0 {
				respond(ctx, 0, nil, util.NewInvalidArgumentErrorf("参数 %s 必须为正整数", key))
				return
			}
			*target = value
		}
	}
	if query.Has("department_id") {
		id, err := strconv.ParseInt(query.Get("department_id"), 10, 64)
		if err != nil || id < 0 {
			respond(ctx, 0, nil, util.NewInvalidArgumentErrorf("无效的部门 ID"))
			return
		}
		opts.DepartmentID = id
	}
	result, err := odm.ListOrganizationPeople(ctx, opts)
	respond(ctx, http.StatusOK, result, err)
}

func people(ctx *context.Base) { listPeople(ctx, false) }

func candidates(ctx *context.Base) { listPeople(ctx, true) }

func person(ctx *context.Base) {
	if id, ok := pathID(ctx); ok {
		result, err := odm.GetOrganizationPerson(ctx, id)
		respond(ctx, http.StatusOK, result, err)
	}
}

func editPerson(ctx *context.Base) {
	id, ok := pathID(ctx)
	var input odm.OrganizationPersonInput
	if ok && parseBody(ctx, &input) {
		respond(ctx, http.StatusNoContent, nil, odm.UpdateOrganizationPerson(ctx, id, input))
	}
}

func movePeople(ctx *context.Base) {
	var input struct {
		IDs []int64 `json:"user_ids"`
		DepartmentID *int64 `json:"department_id"`
	}
	if !parseBody(ctx, &input) {
		return
	}
	if input.DepartmentID == nil {
		respond(ctx, 0, nil, util.NewInvalidArgumentErrorf("请选择目标部门"))
		return
	}
	respond(ctx, http.StatusNoContent, nil, odm.MoveOrganizationPeople(ctx, input.IDs, *input.DepartmentID))
}

func createAccount(ctx *context.Base) {
	var input odm.OrganizationAccountInput
	if parseBody(ctx, &input) {
		id, err := odm.CreateOrganizationAccount(ctx, input)
		respond(ctx, http.StatusCreated, map[string]int64{"id": id}, err)
	}
}

func editAccount(ctx *context.Base) {
	id, ok := pathID(ctx)
	var input odm.OrganizationAccountInput
	if ok && parseBody(ctx, &input) {
		respond(ctx, http.StatusNoContent, nil, odm.EditOrganizationAccount(ctx, id, input))
	}
}
