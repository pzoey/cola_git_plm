// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package admin
import (
 "encoding/json"
 "net/http"
 odm_model "gitea.dev/models/odm"
 "gitea.dev/modules/templates"
 "gitea.dev/services/context"
)
func AILogs(ctx *context.Context){
 page:=ctx.FormInt("page");if page<1{page=1}
 scenario:=ctx.FormTrim("scenario");status:=ctx.FormTrim("status")
 initiatorID := ctx.FormInt64("initiator_id")
 items,total,err:=odm_model.ListAIInteractionsByInitiator(ctx,scenario,status,initiatorID,page,30)
 if err!=nil{ctx.ServerErrorAuto(err);return}
 ctx.Data["Title"]="AI 日志"
 ctx.Data["PageIsAdminAILogs"]=true
 ctx.Data["AILogs"]=items
 ctx.Data["Total"]=total
 ctx.Data["PageNumber"]=page
 ctx.Data["PrevPage"]=page-1
 ctx.Data["NextPage"]=page+1
 ctx.Data["HasNext"]=int64(page*30)<total
 if initiatorID > 0 {
  ctx.Data["InitiatorID"] = initiatorID
 }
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
 var response struct {
  Usage *struct {
   Prompt *int64 `json:"prompt_tokens"`
   Completion *int64 `json:"completion_tokens"`
   Total *int64 `json:"total_tokens"`
  } `json:"usage"`
 }
 if json.Unmarshal([]byte(item.ResponsePayload), &response) == nil && response.Usage != nil {
  ctx.Data["AIUsage"] = response.Usage
 }
 ctx.HTML(http.StatusOK,templates.TplName("admin/ai_log_detail"))
}
