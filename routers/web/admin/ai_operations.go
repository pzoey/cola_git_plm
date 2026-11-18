// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package admin
import (
  "net/http"
 "strconv"
  "strings"
 odm_model "gitea.dev/models/odm"
 "gitea.dev/modules/templates"
 "gitea.dev/services/context"
)
func AIOperations(ctx *context.Context){
 ops,err:=odm_model.ListAIOperations(ctx);if err!=nil{ctx.ServerErrorAuto(err);return}
 ctx.Data["Title"]="AI 操作配置";ctx.Data["PageIsAdminAIOperations"]=true
 ctx.Data["AIOperations"]=ops
 ctx.HTML(http.StatusOK,templates.TplName("admin/ai_operations"))
}
func AIOperationEdit(ctx *context.Context){
 op,err:=odm_model.GetAIOperation(ctx,ctx.PathParamInt64("id"));if err!=nil{ctx.NotFound();return}
 ctx.Data["Title"]="编辑 AI 操作";ctx.Data["PageIsAdminAIOperations"]=true
 ctx.Data["AIOperation"]=op
 ctx.HTML(http.StatusOK,templates.TplName("admin/ai_operation_edit"))
}
func AIOperationSave(ctx *context.Context){
 op,err:=odm_model.GetAIOperation(ctx,ctx.PathParamInt64("id"));if err!=nil{ctx.NotFound();return}
 mode:=ctx.FormTrim("output_mode")
 schema:=ctx.FormTrim("output_schema")
 // The SQL field is retained for configuration review. Execution is restricted to trusted queries.
 op.Name=strings.TrimSpace(ctx.FormTrim("name"))
 op.RoleDefinition=ctx.FormTrim("role_definition")
 op.SystemPrompt=ctx.FormTrim("system_prompt")
 op.UserPrompt=ctx.FormTrim("user_prompt")
 op.QueryTemplate=ctx.FormTrim("query_template")
 op.OutputMode=mode;op.OutputSchema=schema;op.OutputExample=ctx.FormTrim("output_example")
 op.Provider=ctx.FormTrim("provider")
 op.ModelName=ctx.FormTrim("model_name")
 op.MaxTokens=ctx.FormInt("max_tokens")
 op.TimeoutSeconds=ctx.FormInt("timeout_seconds")
 op.TriggerEvent=ctx.FormTrim("trigger_event")
 op.DelaySeconds=ctx.FormInt("delay_seconds")
 op.Enabled=ctx.FormTrim("enabled")=="on";op.AutoExecute=ctx.FormTrim("auto_execute")=="on"
 op.Temperature,_=strconv.ParseFloat(ctx.FormTrim("temperature"),64)
 op.Version++;op.UpdatedBy=ctx.Doer.ID
 if err:=odm_model.SaveAIOperation(ctx,op);err!=nil{ctx.ServerErrorAuto(err);return}
 ctx.Flash.Success("AI 操作配置已保存")
 ctx.Redirect("/-/admin/monitor/ai_operations")
}

func AIOperationToggle(ctx *context.Context){
 op,err:=odm_model.GetAIOperation(ctx,ctx.PathParamInt64("id"));if err!=nil{ctx.NotFound();return}
 op.Enabled=!op.Enabled
 op.Version++
 op.UpdatedBy=ctx.Doer.ID
 if err:=odm_model.SaveAIOperation(ctx,op);err!=nil{ctx.ServerErrorAuto(err);return}
 if op.Enabled{ctx.Flash.Success("AI 操作已启用")}else{ctx.Flash.Success("AI 操作已停用")}
 ctx.Redirect("/-/admin/monitor/ai_operations")
}
