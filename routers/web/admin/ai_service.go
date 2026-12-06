// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package admin
import (
 "net/http"
 odm_model "gitea.dev/models/odm"
 "gitea.dev/modules/setting"
 "gitea.dev/modules/templates"
 "gitea.dev/services/context"
)
func AIServiceSettings(ctx *context.Context){
 cfg,err:=odm_model.GetAIServiceSettings(ctx);if err!=nil{ctx.ServerErrorAuto(err);return}
 ctx.Data["Title"]="AI 服务设置";ctx.Data["PageIsAdminAIService"]=true
 cfg.APIKey="" // Never expose decrypted credentials to the template.
 ctx.Data["AIService"]=cfg
 if err:=loadAIAssistantSettings(ctx);err!=nil{ctx.ServerErrorAuto(err);return}
 ctx.HTML(http.StatusOK,templates.TplName("admin/ai_service_settings"))
}
func SaveAIServiceSettings(ctx *context.Context){
 baseURL:=ctx.FormTrim("base_url")
 apiKey:=ctx.FormString("api_key")
 model:=ctx.FormTrim("model")
 enabled:=ctx.FormTrim("enabled")=="on"
 if err:=odm_model.SaveAIServiceSettings(ctx,baseURL,apiKey,model,enabled,ctx.FormTrim("vision_model"));err!=nil{ctx.ServerErrorAuto(err);return}
 ctx.Flash.Success("AI 服务设置已保存")
 ctx.Redirect(setting.AppSubURL+"/-/admin/config/ai")
}
