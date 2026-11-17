// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package admin
import (
 "encoding/json"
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
 if mode!="text"&&mode!="markdown"&&mode!="json"{ctx.Flash.Error("输出模式无效");ctx.Redirect("/-/admin/monitor/ai_operations");return}
 schema:=ctx.FormTrim("output_schema")
 if mode=="json"&&schema!=""{var obj map[string]any;if json.Unmarshal([]byte(schema),&obj)!=nil{ctx.Flash.Error("JSON Schema 格式错误");ctx.Redirect("/-/admin/monitor/ai_operations");return}}
 // The SQL field is retained for configuration review. Execution is restricted to trusted queries.
 op.Name=strings.TrimSpace(ctx.FormTrim("name"))
 op.RoleDefinition=ctx.FormTrim("role_definition")
 op.SystemPrompt=ctx.FormTrim("system_prompt")
 op.UserPrompt=ctx.FormTrim("user_prompt")
 op.QueryTemplate=ctx.FormTrim("query_template")
 op.OutputMode=mode;op.OutputSchema=schema;op.OutputExample=ctx.FormTrim("output_example")
 op.Enabled=ctx.FormTrim("enabled")=="on";op.AutoExecute=ctx.FormTrim("auto_execute")=="on"
 if op.AutoExecute{op.AutoExecute=false;ctx.Flash.Warning("自动执行调度尚未启用，已保留为关闭")}
 op.Temperature,_=strconv.ParseFloat(ctx.FormTrim("temperature"),64)
 if op.Temperature<0||op.Temperature>2{op.Temperature=0.2}
 op.Version++;op.UpdatedBy=ctx.Doer.ID
 if err:=odm_model.SaveAIOperation(ctx,op);err!=nil{ctx.ServerErrorAuto(err);return}
 ctx.Flash.Success("AI 操作配置已保存")
 ctx.Redirect("/-/admin/monitor/ai_operations")
}
