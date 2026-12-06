// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
 "context"
 "time"
 "gitea.dev/models/db"
 "fmt"
 "xorm.io/xorm"
)

// AIInteraction is an audit trail for a single AI request, not an approval.
type AIInteraction struct {
 ID int64 `xorm:"pk autoincr"`
 BusinessType string `xorm:"VARCHAR(64) NOT NULL INDEX"`
 BusinessID int64 `xorm:"NOT NULL INDEX"`
 Scenario string `xorm:"VARCHAR(100) NOT NULL INDEX"`
 InitiatorID int64 `xorm:"NOT NULL INDEX"`
 Provider string `xorm:"VARCHAR(64)"`
 ModelName string `xorm:"VARCHAR(128)"`
 RoleDefinition string `xorm:"TEXT"`
 SystemPrompt string `xorm:"TEXT"`
 UserPrompt string `xorm:"LONGTEXT"`
 QueryManifest string `xorm:"TEXT"`
 InputSnapshot string `xorm:"LONGTEXT"`
 RequestPayload string `xorm:"LONGTEXT"`
 ResponsePayload string `xorm:"LONGTEXT"`
 ResultText string `xorm:"LONGTEXT"`
 Status string `xorm:"VARCHAR(24) NOT NULL INDEX"`
 ErrorMessage string `xorm:"TEXT"`
 DurationMS int64 `xorm:"BIGINT"`
 StartedAt time.Time `xorm:"DATETIME"`
 CompletedAt time.Time `xorm:"DATETIME"`
 CreatedAt time.Time `xorm:"created"`
 UpdatedAt time.Time `xorm:"updated"`
}
func (AIInteraction) TableName() string {return "odm_ai_interaction"}
func init(){db.RegisterModel(new(AIInteraction))}
func InsertAIInteraction(ctx context.Context, item *AIInteraction) error {
 _,err:=db.GetEngine(ctx).Insert(item);return err
}
func UpdateAIInteraction(ctx context.Context,item *AIInteraction) error {
 _,err:=db.GetEngine(ctx).ID(item.ID).AllCols().Update(item);return err
}

func ListAIInteractions(ctx context.Context, scenario, status string, page, pageSize int) ([]*AIInteraction, int64, error) {
	return ListAIInteractionsByInitiator(ctx, scenario, status, 0, page, pageSize)
}

func ListAIInteractionsByInitiator(ctx context.Context, scenario, status string, initiatorID int64, page, pageSize int) ([]*AIInteraction, int64, error) {
 if page<1{page=1};if pageSize<1||pageSize>100{pageSize=30}
 query:=func()*xorm.Session{
  q:=db.GetEngine(ctx).Table("odm_ai_interaction")
  if scenario!=""{q=q.Where("scenario = ?",scenario)}
  if status!=""{q=q.Where("status = ?",status)}
  if initiatorID > 0 {
   q = q.Where("initiator_id = ?", initiatorID)
  }
  return q
 }
 total,err:=query().Count(new(AIInteraction));if err!=nil{return nil,0,err}
 items:=make([]*AIInteraction,0)
 err=query().Desc("id").Limit(pageSize,(page-1)*pageSize).Find(&items)
 return items,total,err
}
func GetAIInteraction(ctx context.Context,id int64)(*AIInteraction,error){
 item:=new(AIInteraction)
 has,err:=db.GetEngine(ctx).ID(id).Get(item)
 if err!=nil{return nil,err};if !has{return nil,fmt.Errorf("日志不存在")}
 return item,nil
}
