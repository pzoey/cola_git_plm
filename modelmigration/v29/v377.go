// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package v29
import ("context";"time";"gitea.dev/modelmigration/base")
type aiOperationV377 struct {
 ID int64 `xorm:"pk autoincr"`
 Code string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
 Name string `xorm:"VARCHAR(255) NOT NULL"`
 BusinessType string `xorm:"VARCHAR(64) NOT NULL"`
 Description string `xorm:"TEXT"`
 Enabled bool `xorm:"NOT NULL DEFAULT 1"`
 AutoExecute bool `xorm:"NOT NULL DEFAULT 0"`
 TriggerEvent string `xorm:"VARCHAR(100)"`
 DelaySeconds int `xorm:"INT"`
 Provider string `xorm:"VARCHAR(64)"`
 ModelName string `xorm:"VARCHAR(128)"`
 RoleDefinition string `xorm:"TEXT"`
 SystemPrompt string `xorm:"TEXT"`
 UserPrompt string `xorm:"TEXT"`
 QueryTemplate string `xorm:"LONGTEXT"`
 OutputMode string `xorm:"VARCHAR(20)"`
 OutputSchema string `xorm:"LONGTEXT"`
 OutputExample string `xorm:"LONGTEXT"`
 Temperature float64 `xorm:"DOUBLE"`
 MaxTokens int `xorm:"INT"`
 TimeoutSeconds int `xorm:"INT"`
 Version int `xorm:"INT NOT NULL DEFAULT 1"`
 UpdatedBy int64 `xorm:"BIGINT"`
 CreatedAt time.Time `xorm:"created"`
 UpdatedAt time.Time `xorm:"updated"`
}
func (aiOperationV377) TableName()string{return "odm_ai_operation"}
type aiJobV377 struct {
 ID int64 `xorm:"pk autoincr"`
 OperationID int64 `xorm:"NOT NULL INDEX"`
 BusinessID int64 `xorm:"NOT NULL INDEX"`
 TriggerKey string `xorm:"VARCHAR(255) UNIQUE"`
 InitiatorID int64 `xorm:"BIGINT"`
 Status string `xorm:"VARCHAR(24) NOT NULL INDEX"`
 Attempts int `xorm:"INT"`
 RunAfter time.Time `xorm:"DATETIME INDEX"`
 InteractionID int64 `xorm:"BIGINT"`
 ErrorMessage string `xorm:"TEXT"`
 CreatedAt time.Time `xorm:"created"`
 UpdatedAt time.Time `xorm:"updated"`
}
func (aiJobV377)TableName()string{return "odm_ai_job"}

func AddODMAIOperations(_ context.Context,x base.EngineMigration)error{
 if err:=x.Sync(new(aiOperationV377),new(aiJobV377));err!=nil{return err}
 count,err:=x.Where("code = ?","project_initial_review").Count(new(aiOperationV377));if err!=nil{return err}
 if count==0{
  _,err=x.Insert(&aiOperationV377{Code:"project_initial_review",Name:"项目创建评审",BusinessType:"project",Description:"项目资料完整性和风险评估",Enabled:true,AutoExecute:false,TriggerEvent:"project.created",Provider:"tokenhub",RoleDefinition:"项目评审辅助专家",SystemPrompt:"你是ColaGitPLM的项目评审辅助专家。只根据提供的数据，简洁输出：项目概况、资料完整性、目标与计划风险、待补充信息、建议结论。缺失数据明确说明，不编造事实。AI意见仅供参考，不代表审批通过。",UserPrompt:"请评审以下项目数据：\\n{{snapshot}}",QueryTemplate:"GetProjectByID(project_id); SumProjectOrders(project_id); ListProjectMilestones(project_id)",OutputMode:"text",Temperature:0.2,TimeoutSeconds:35,Version:1})
 }
 return err
}
