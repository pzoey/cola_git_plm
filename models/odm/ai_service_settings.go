// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package odm
import (
 "context"
 "fmt"
 system_model "gitea.dev/models/system"
 "gitea.dev/modules/secret"
 "gitea.dev/modules/setting"
)
const (
 aiBaseURLKey="odm.ai.tokenhub.base_url"
 aiAPIKeyKey="odm.ai.tokenhub.api_key"
 aiVisionModelKey="odm.ai.tokenhub.vision_model"
 aiModelKey="odm.ai.tokenhub.model"
 aiEnabledKey="odm.ai.enabled"
)
type AIServiceSettings struct {BaseURL string; APIKeySet bool; APIKey string; Model string; VisionModel string; Enabled bool}
func GetAIServiceSettings(ctx context.Context)(*AIServiceSettings,error){
 _,values,err:=system_model.GetAllSettings(ctx);if err!=nil{return nil,err}
 out:=&AIServiceSettings{BaseURL:values[aiBaseURLKey],Model:values[aiModelKey],VisionModel:values[aiVisionModelKey],Enabled:values[aiEnabledKey]=="true"}
 encrypted:=values[aiAPIKeyKey]
 if encrypted!=""{plain,err:=secret.DecryptSecret(setting.SecretKey,encrypted);if err!=nil{return nil,fmt.Errorf("解密 TokenHub API Key 失败: %w",err)};out.APIKey=plain;out.APIKeySet=plain!=""}
 return out,nil
}
func SaveAIServiceSettings(ctx context.Context,baseURL,apiKey,model string,enabled bool, visionModel ...string)error{
 values:=map[string]string{aiBaseURLKey:baseURL,aiModelKey:model,aiEnabledKey:fmt.Sprint(enabled)}
 if len(visionModel)>0 {values[aiVisionModelKey]=visionModel[0]}
 if apiKey!=""{encrypted,err:=secret.EncryptSecret(setting.SecretKey,apiKey);if err!=nil{return err};values[aiAPIKeyKey]=encrypted}
 return system_model.SetSettings(ctx,values)
}
