// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package admin
import (
 "net/http"
 odm_model "gitea.dev/models/odm"
 "gitea.dev/modules/templates"
 "gitea.dev/services/context"
)
func AILogs(ctx *context.Context){
 page:=ctx.FormInt("page");if page<1{page=1}
 scenario:=ctx.FormTrim("scenario");status:=ctx.FormTrim("status")
 items,total,err:=odm_model.ListAIInteractions(ctx,scenario,status,page,30)
 if err!=nil{ctx.ServerErrorAuto(err);return}
 ctx.Data["Title"]="AI 日志"
 ctx.Data["PageIsAdminAILogs"]=true
 ctx.Data["AILogs"]=items
 ctx.Data["Total"]=total
 ctx.Data["PageNumber"]=page
 ctx.Data["PrevPage"]=page-1
 ctx.Data["NextPage"]=page+1
 ctx.Data["HasNext"]=int64(page*30)<total
 ctx.Data["Scenario"]=scenario
 ctx.Data["Status"]=status
 ctx.HTML(http.StatusOK,templates.TplName("admin/ai_logs"))
}
func AILogDetail(ctx *context.Context){
 item,err:=odm_model.GetAIInteraction(ctx,ctx.PathParamInt64("id"))
 if err!=nil{ctx.NotFound();return}
 ctx.Data["Title"]="AI 日志详情"
 ctx.Data["PageIsAdminAILogs"]=true
 ctx.Data["AILog"]=item
 ctx.HTML(http.StatusOK,templates.TplName("admin/ai_log_detail"))
}
