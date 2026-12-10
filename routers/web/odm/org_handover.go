// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/templates"
	"gitea.dev/modules/util"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// Transfer / resignation handover page (T33 ORG-06). Server rendered from the
// 「待处理」 view of the organization user page: per category count and first
// rows, the receiver, follow/stay per category for a transfer, and the open
// approval tasks. Authorized per kind by odm:admin_users:transfer or
// odm:admin_users:resign; the menu guard has checked admin_users.

const tplOrgHandover templates.TplName = "admin/odm/organization_handover"

func handoverPerm(kind string) string {
	if kind == odm_model.HandoverKindTransfer {
		return "odm:admin_users:transfer"
	}
	return "odm:admin_users:resign"
}

func handoverKind(ctx *context.Context) string {
	if kind := ctx.FormTrim("kind"); kind == odm_model.HandoverKindTransfer {
		return kind
	}
	return odm_model.HandoverKindResign
}

func handoverPageURL(userID int64, kind string, pendingID, targetID int64) string {
	query := url.Values{"kind": {kind}}
	if pendingID > 0 {
		query.Set("pending", strconv.FormatInt(pendingID, 10))
	}
	if targetID > 0 {
		query.Set("to", strconv.FormatInt(targetID, 10))
	}
	return fmt.Sprintf("%s/-/admin/users/%d/handover?%s", setting.AppSubURL, userID, query.Encode())
}

func formInt64(ctx *context.Context, name string) int64 {
	value, _ := strconv.ParseInt(ctx.FormTrim(name), 10, 64)
	return value
}

// HandoverPage renders the handover form of one person.
func HandoverPage(ctx *context.Context) {
	kind := handoverKind(ctx)
	if !hasPerm(ctx, handoverPerm(kind)) {
		renderPermNoAccess(ctx, handoverPerm(kind))
		return
	}
	userID := ctx.PathParamInt64("id")
	preview, err := odm_service.PreviewHandover(ctx, kind, userID, formInt64(ctx, "pending"), formInt64(ctx, "to"))
	if err != nil {
		switch {
		case errors.Is(err, util.ErrInvalidArgument):
			ctx.Flash.Error(strings.TrimSuffix(err.Error(), ": "+util.ErrInvalidArgument.Error()))
			ctx.Redirect(setting.AppSubURL + "/-/admin/users?view=pending")
		case errors.Is(err, util.ErrNotExist):
			ctx.NotFound()
		default:
			ctx.ServerErrorAuto(err)
		}
		return
	}
	records, err := odm_service.ListHandoverRecords(ctx, userID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	departments, err := odm_service.ListOrgShareDepartments(ctx)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	title := "办理离职"
	if kind == odm_model.HandoverKindTransfer {
		title = "办理调动"
	}
	ctx.Data["Title"] = title
	ctx.Data["PageIsAdmin"] = true
	ctx.Data["PageIsAdminUsers"] = true
	ctx.Data["OrgUsersSiteAdmin"] = user_model.DoerIsSiteAdminFullAccess(ctx.Doer)
	ctx.Data["Handover"] = preview
	ctx.Data["HandoverRecords"] = records
	ctx.Data["HandoverDepartments"] = departments
	ctx.Data["HandoverAction"] = fmt.Sprintf("%s/-/admin/users/%d/handover", setting.AppSubURL, userID)
	ctx.Data["HandoverIsTransfer"] = kind == odm_model.HandoverKindTransfer
	ctx.Data["HandoverModeFollow"] = odm_service.HandoverModeFollow
	ctx.Data["HandoverModeStay"] = odm_service.HandoverModeStay
	ctx.Data["HandoverCanTransferApprovals"] = odm_service.CanTransferApprovals(ctx, ctx.Doer)
	ctx.HTML(http.StatusOK, tplOrgHandover)
}

// HandoverSubmit performs the handover and goes back to the 「待处理」 view.
func HandoverSubmit(ctx *context.Context) {
	kind := handoverKind(ctx)
	if !hasPerm(ctx, handoverPerm(kind)) {
		renderPermNoAccess(ctx, handoverPerm(kind))
		return
	}
	userID := ctx.PathParamInt64("id")
	pendingID, targetID := formInt64(ctx, "pending"), formInt64(ctx, "to_department_id")
	back := handoverPageURL(userID, kind, pendingID, targetID)
	if err := ctx.Req.ParseForm(); err != nil {
		ctx.Flash.Error("提交内容无效")
		ctx.Redirect(back)
		return
	}
	input := odm_service.HandoverInput{
		Kind: kind, PendingChangeID: pendingID, TargetDepartmentID: targetID,
		ReceiverID: formInt64(ctx, "receiver_id"), CrossDepartment: ctx.FormTrim("cross_department") == "true",
		Reason: ctx.FormTrim("reason"), BatchID: ctx.FormTrim("batch"),
		Modes: map[string]string{}, Expected: map[string]int64{},
	}
	if input.CrossDepartment {
		// Another department: the receiver is named by user name.
		input.ReceiverID = 0
		if name := ctx.FormTrim("receiver_name"); name != "" {
			receiver, err := user_model.GetUserByName(ctx, name)
			if err != nil {
				if user_model.IsErrUserNotExist(err) {
					ctx.Flash.Error("其他部门接收人的用户名不存在")
				} else {
					log.Error("Handover receiver lookup: %v", err)
					ctx.Flash.Error("查询接收人失败")
				}
				ctx.Redirect(back)
				return
			}
			input.ReceiverID = receiver.ID
		}
	}
	for key, values := range ctx.Req.PostForm {
		if len(values) == 0 {
			continue
		}
		if code, ok := strings.CutPrefix(key, "mode_"); ok {
			input.Modes[code] = strings.TrimSpace(values[0])
		} else if key == "approval_task" {
			for _, value := range values {
				if id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil && id > 0 {
					input.ApprovalTaskIDs = append(input.ApprovalTaskIDs, id)
				}
			}
		} else if code, ok := strings.CutPrefix(key, "expect_"); ok {
			if n, err := strconv.ParseInt(strings.TrimSpace(values[0]), 10, 64); err == nil {
				input.Expected[code] = n
			}
		}
	}
	result, err := odm_service.ExecuteHandover(ctx, ctx.Doer, userID, input)
	if err != nil {
		switch {
		case errors.Is(err, util.ErrInvalidArgument):
			ctx.Flash.Error(strings.TrimSuffix(err.Error(), ": "+util.ErrInvalidArgument.Error()))
		case errors.Is(err, util.ErrNotExist):
			ctx.Flash.Error("人员账号或部门不存在")
		default:
			log.Error("Handover %s of user %d: %v", kind, userID, err)
			ctx.Flash.Error("办理交接失败，已整体回滚，可重试")
		}
		ctx.Redirect(back)
		return
	}
	ctx.Flash.Success(odm_service.HandoverSuccessMessage(kind, result))
	ctx.Redirect(setting.AppSubURL + "/-/admin/users?view=pending")
}

const tplOrgHandoverPick templates.TplName = "admin/odm/organization_handover_pick"

// HandoverPickPage is the server rendered person picker of the resignation
// handover, opened by the 「办理离职」 link of the people list toolbar
// (button odm:admin_users:resign, checked by the route). A keyword that is an
// existing user name goes straight to that person's handover page; otherwise
// the matching people are listed with a 「办理离职」 link each. The old
// TS dialog (odm-resign-dialog) keeps its markup but has no entry any more.
func HandoverPickPage(ctx *context.Context) {
	target := setting.AppSubURL + "/-/admin/users/handover?kind=resign"
	keyword := ctx.FormTrim("q")
	if keyword != "" {
		user, err := user_model.GetIndividualUserByName(ctx, keyword)
		switch {
		case err == nil:
			ctx.Redirect(handoverPageURL(user.ID, odm_model.HandoverKindResign, 0, 0))
			return
		case !user_model.IsErrUserNotExist(err):
			ctx.ServerErrorAuto(err)
			return
		}
	}
	page := max(ctx.FormInt("page"), 1)
	size := resolveListPageSize(ctx, "handover_pick")
	people, err := odm_service.ListOrganizationPeople(ctx, odm_service.OrganizationPeopleOptions{
		PersonnelOnly: true, Keyword: keyword, Page: page, Limit: size,
	})
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "办理离职"
	ctx.Data["PageIsAdmin"] = true
	ctx.Data["PageIsAdminUsers"] = true
	ctx.Data["CurrentURL"] = ctx.Req.URL.RequestURI()
	ctx.Data["HandoverPickURL"] = target
	ctx.Data["HandoverPickKeyword"] = keyword
	ctx.Data["HandoverPickPeople"], ctx.Data["HandoverPickPager"] = people.Items, newListPager(ctx, "handover_pick", "page", people.Total, people.Page, people.Limit)
	ctx.HTML(http.StatusOK, tplOrgHandoverPick)
}
