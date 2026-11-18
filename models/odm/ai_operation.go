// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package odm
import (
 "context"
 "fmt"
 "time"
 "gitea.dev/models/db"
)
type AIOperation struct {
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
func (AIOperation) TableName()string{return "odm_ai_operation"}
type AIJob struct {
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
func (AIJob)TableName()string{return "odm_ai_job"}
func init(){
 db.RegisterModel(new(AIOperation))
 db.RegisterModel(new(AIJob))
}
func GetAIOperationByCode(ctx context.Context,code string)(*AIOperation,error){
 op:=new(AIOperation);has,err:=db.GetEngine(ctx).Where("code = ?",code).Get(op)
 if err!=nil{return nil,err};if !has{return nil,fmt.Errorf("AI 操作不存在: %s",code)}
 return op,nil
}
func ListAIOperations(ctx context.Context)([]*AIOperation,error){
 ops:=make([]*AIOperation,0);err:=db.GetEngine(ctx).Asc("id").Find(&ops);return ops,err
}
func SaveAIOperation(ctx context.Context,op *AIOperation)error{
 if op.ID==0{_,err:=db.GetEngine(ctx).Insert(op);return err}
 _,err:=db.GetEngine(ctx).ID(op.ID).AllCols().Update(op);return err
}
func GetAIOperation(ctx context.Context,id int64)(*AIOperation,error){
 op:=new(AIOperation);has,err:=db.GetEngine(ctx).ID(id).Get(op)
 if err!=nil{return nil,err};if !has{return nil,fmt.Errorf("AI 操作不存在")};return op,nil
}

