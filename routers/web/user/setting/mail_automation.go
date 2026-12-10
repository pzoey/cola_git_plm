// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	mail_model "gitea.dev/models/mail"
	"gitea.dev/modules/templates"
	"gitea.dev/services/context"
	mail_service "gitea.dev/services/mail"
)

var mailRunStatuses = []struct{ Value, Label string }{
	{"running", "处理中"}, {"created", "已创建"}, {"duplicate", "已有事项"}, {"review", "待人工核对"}, {"skipped", "已跳过"}, {"failed", "失败"},
}

func MailRequirementRuns(ctx *context.Context) {
	mailData(ctx, "邮件历史转换日志")
	accountID := ctx.FormInt64("account_id")
	status := ctx.FormTrim("status")
	valid := status == ""
	for _, item := range mailRunStatuses {
		if item.Value == status {
			valid = true
		}
	}
	if !valid {
		ctx.HTTPError(http.StatusBadRequest, "无效的运行状态")
		return
	}
	accounts, err := mail_service.Accounts(ctx, ctx.Doer.ID)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	if accountID > 0 {
		if _, err := mail_service.Account(ctx, ctx.Doer.ID, accountID); err != nil {
			if errors.Is(err, mail_service.ErrNotFound) {
				ctx.NotFound()
			} else {
				ctx.ServerErrorAuto(err)
			}
			return
		}
	}
	page := min(100000, max(1, ctx.FormInt("page")))
	runs, total, err := mail_model.ListRequirementRuns(ctx, ctx.Doer.ID, accountID, status, page)
	if err != nil {
		ctx.ServerErrorAuto(err)
		return
	}
	labels := map[string]string{}
	for _, item := range mailRunStatuses {
		labels[item.Value] = item.Label
	}
	stages := map[string]string{"mail": "读取邮件", "deduplicate": "查重", "customer": "定位客户", "lead": "匹配线索", "compare": "比对已有事项", "intent": "分析意图", "create": "创建工作事项"}
	ctx.Data["MailRunAccounts"], ctx.Data["MailRunAccountID"] = accounts, accountID
	ctx.Data["MailRunStatuses"], ctx.Data["MailRunStatus"] = mailRunStatuses, status
	ctx.Data["MailRunRows"], ctx.Data["MailRunTotal"], ctx.Data["MailRunPage"] = runs, total, page
	ctx.Data["MailRunStatusLabels"], ctx.Data["MailRunStageLabels"] = labels, stages
	v := url.Values{}
	if accountID > 0 {
		v.Set("account_id", strconv.FormatInt(accountID, 10))
	}
	if status != "" {
		v.Set("status", status)
	}
	if page > 1 {
		v.Set("page", strconv.Itoa(page-1))
		ctx.Data["MailRunPrev"] = mailURL("/run-logs?") + v.Encode()
	}
	if int64(page)*30 < total {
		v.Set("page", strconv.Itoa(page+1))
		ctx.Data["MailRunNext"] = mailURL("/run-logs?") + v.Encode()
	}
	ctx.HTML(http.StatusOK, templates.TplName("user/settings/mail_automation_runs"))
}

// MailConversionRetired rejects stale links and forms without reading or writing mail.
func MailConversionRetired(ctx *context.Context) {
	ctx.HTTPError(http.StatusGone, "旧版邮件业务转换已停用；请在线索中登记工作事项")
}
