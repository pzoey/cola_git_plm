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
	odm_service "gitea.dev/services/odm"
)

var mailRunStatuses = []struct{Value, Label string}{
	{"running","处理中"},{"created","已创建"},{"duplicate","已有事项"},{"review","待人工核对"},{"skipped","已跳过"},{"failed","失败"},
}

func MailRequirementRuns(ctx *context.Context) {
	mailData(ctx,"邮件运行日志")
	accountID:=ctx.FormInt64("account_id")
	status:=ctx.FormTrim("status")
	valid:=status==""
	for _,item:=range mailRunStatuses {if item.Value==status {valid=true}}
	if !valid {ctx.HTTPError(http.StatusBadRequest,"无效的运行状态");return}
	accounts,err:=mail_service.Accounts(ctx,ctx.Doer.ID)
	if err!=nil{ctx.ServerErrorAuto(err);return}
	if accountID>0 {
		if _,err:=mail_service.Account(ctx,ctx.Doer.ID,accountID);err!=nil{
			if errors.Is(err,mail_service.ErrNotFound){ctx.NotFound()}else{ctx.ServerErrorAuto(err)}
			return
		}
	}
	page:=min(100000,max(1,ctx.FormInt("page")))
	runs,total,err:=mail_model.ListRequirementRuns(ctx,ctx.Doer.ID,accountID,status,page)
	if err!=nil {ctx.ServerErrorAuto(err);return}
	labels:=map[string]string{}
	for _,item:=range mailRunStatuses {labels[item.Value]=item.Label}
	stages:=map[string]string{"mail":"读取邮件","deduplicate":"查重","customer":"定位客户","lead":"匹配线索","compare":"比对已有事项","intent":"分析意图","create":"创建工作事项"}
	ctx.Data["MailRunAccounts"],ctx.Data["MailRunAccountID"]=accounts,accountID
	ctx.Data["MailRunStatuses"],ctx.Data["MailRunStatus"]=mailRunStatuses,status
	ctx.Data["MailRunRows"],ctx.Data["MailRunTotal"],ctx.Data["MailRunPage"]=runs,total,page
	ctx.Data["MailRunStatusLabels"],ctx.Data["MailRunStageLabels"]=labels,stages
	v:=url.Values{}
	if accountID>0 {v.Set("account_id",strconv.FormatInt(accountID,10))}
	if status!="" {v.Set("status",status)}
	if page>1 {v.Set("page",strconv.Itoa(page-1));ctx.Data["MailRunPrev"]=mailURL("/run-logs?")+v.Encode()}
	if int64(page)*30<total {v.Set("page",strconv.Itoa(page+1));ctx.Data["MailRunNext"]=mailURL("/run-logs?")+v.Encode()}
	ctx.HTML(http.StatusOK,templates.TplName("user/settings/mail_automation_runs"))
}

func MailRequirementAutomationSave(ctx *context.Context) {
	enable:=ctx.FormTrim("enable")
	if enable!="true" && enable!="false" {ctx.HTTPError(http.StatusBadRequest,"无效的自动化设置");return}
	if enable=="true" && ctx.FormTrim("consent")!="true" {
		ctx.Flash.Error("请先确认允许站点 AI 分析该邮箱的新入站邮件。")
		ctx.Redirect(mailURL("/accounts"))
		return
	}
	if err:=odm_service.SetMailRequirementAutomation(ctx,ctx.Doer,ctx.PathParamInt64("id"),enable=="true");err!=nil {
		if errors.Is(err,mail_service.ErrNotFound){ctx.NotFound();return}
		ctx.Flash.Error(err.Error())
	} else if enable=="true" {
		ctx.Flash.Success("已开启邮件自动转工作事项，只处理启用后收到的新邮件。")
	} else {
		ctx.Flash.Success("已关闭邮件自动转工作事项，运行日志保留。")
	}
	ctx.Redirect(mailURL("/accounts"))
}
