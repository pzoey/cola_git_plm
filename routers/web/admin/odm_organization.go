// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package admin

import (
	"fmt"
	"net/http"

	"gitea.dev/modules/setting"
	"gitea.dev/services/context"
	odm_service "gitea.dev/services/odm"
)

// ODMOrganization answers /-/admin/odm/organization by sending the browser to
// the standard account management address /-/admin/users.
func ODMOrganization(ctx *context.Context) {
	target := setting.AppSubURL + "/-/admin/users"
	if ctx.Req.URL.RawQuery != "" {
		target += "?" + ctx.Req.URL.RawQuery
	}
	ctx.Redirect(target, http.StatusFound)
}

func ODMDingTalk(ctx *context.Context) {
	page := ctx.FormInt("notice_page")
	if page <= 0 {
		page = 1
	}
	pageSize := 20
	notices, total, err := odm_service.ListDingTalkNoticeReviews(ctx, page, pageSize)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	ctx.Data["Title"] = "钉钉集成"
	ctx.Data["PageIsAdminDingTalk"] = true
	noticeEnabled, configErr := setting.DingTalkTaskNotificationsEnabled()
	if configErr != nil {
		ctx.ServerErrorAuto(configErr)
		return
	}
	ctx.Data["DingTalkTaskNoticeEnabled"] = noticeEnabled
	ctx.Data["DingTalkNotices"] = notices
	ctx.Data["DingTalkNoticeTotal"] = total
	ctx.Data["DingTalkNoticePage"] = page
	if page > 1 {
		ctx.Data["DingTalkNoticePrevURL"] = fmt.Sprintf("%s/-/admin/odm/dingtalk?notice_page=%d", setting.AppSubURL, page-1)
	}
	if int64(page*pageSize) < total {
		ctx.Data["DingTalkNoticeNextURL"] = fmt.Sprintf("%s/-/admin/odm/dingtalk?notice_page=%d", setting.AppSubURL, page+1)
	}
	ctx.HTML(http.StatusOK, "admin/odm/dingtalk")
}

func ODMDingTalkNoticeRetry(ctx *context.Context) {
	noticeID := ctx.PathParamInt64("id")
	notice, err := odm_service.RetryDingTalkNotice(ctx, ctx.Doer, noticeID)
	if err != nil {
		ctx.Flash.Error(err.Error())
	} else if notice != nil && notice.Status == "sent" {
		ctx.Flash.Success(fmt.Sprintf("通知 #%d 重试成功", noticeID))
	} else {
		ctx.Flash.Warning(fmt.Sprintf("通知 #%d 已重试，仍未成功，请查看失败原因", noticeID))
	}
	ctx.RedirectToCurrentSite(ctx.FormString("redirect_to"), setting.AppSubURL+"/-/admin/odm/dingtalk")
}

// ODMDingTalkTaskNoticeSettings saves the independent ColaFlow task-notice switch.
func ODMDingTalkTaskNoticeSettings(ctx *context.Context) {
	enabled := ctx.FormBool("enabled")
	if err := setting.SetDingTalkTaskNotificationsEnabled(enabled); err != nil {
		ctx.Flash.Error("保存钉钉工作通知配置失败：" + err.Error())
	} else if enabled {
		ctx.Flash.Success("钉钉工作通知已开启。")
	} else {
		ctx.Flash.Success("钉钉工作通知已关闭，站内通知不受影响。")
	}
	ctx.Redirect(setting.AppSubURL + "/-/admin/odm/dingtalk")
}
