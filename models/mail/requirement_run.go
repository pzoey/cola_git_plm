// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package mail

import (
	"context"
	"time"

	"gitea.dev/models/db"

	"xorm.io/xorm"
)

type RequirementRun struct {
	ID int64 `xorm:"pk autoincr"`
	UserID int64 `xorm:"NOT NULL INDEX"`
	AccountID int64 `xorm:"NOT NULL INDEX"`
	MessageID int64 `xorm:"NOT NULL UNIQUE"`
	CustomerID int64 `xorm:"NOT NULL DEFAULT 0"`
	LeadID int64 `xorm:"NOT NULL DEFAULT 0"`
	CategoryID int64 `xorm:"NOT NULL DEFAULT 0"`
	WorkItemID int64 `xorm:"NOT NULL DEFAULT 0"`
	InteractionID int64 `xorm:"NOT NULL DEFAULT 0"`
	Status string `xorm:"VARCHAR(24) NOT NULL INDEX"`
	Stage string `xorm:"VARCHAR(24) NOT NULL"`
	Reason string `xorm:"VARCHAR(500)"`
	StartedAt time.Time
	FinishedAt time.Time
}

func (RequirementRun) TableName() string {return "odm_mail_requirement_run"}

func init(){db.RegisterModel(new(RequirementRun))}

type RequirementRunRow struct {
	RequirementRun `xorm:"extends"`
	Subject string
	AccountName string
}

func ListRequirementRuns(ctx context.Context,userID,accountID int64,status string,page int)([]RequirementRunRow,int64,error){
	if page<1 {page=1}
	query:=func() *xorm.Session {
		q:=db.GetEngine(ctx).Table("odm_mail_requirement_run").Where("odm_mail_requirement_run.user_id = ?",userID)
		if accountID>0 {q.And("odm_mail_requirement_run.account_id = ?",accountID)}
		if status!="" {q.And("odm_mail_requirement_run.status = ?",status)}
		return q
	}
	count,err:=query().Count(new(RequirementRun))
	if err!=nil {return nil,0,err}
	rows:=make([]RequirementRunRow,0)
	err=query().Select("odm_mail_requirement_run.*, odm_mail_message.subject, odm_mail_account.name AS account_name").
		Join("LEFT","odm_mail_message","odm_mail_message.id = odm_mail_requirement_run.message_id AND odm_mail_message.user_id = odm_mail_requirement_run.user_id").
		Join("LEFT","odm_mail_account","odm_mail_account.id = odm_mail_requirement_run.account_id AND odm_mail_account.user_id = odm_mail_requirement_run.user_id").
		Desc("odm_mail_requirement_run.id").Limit(30,(page-1)*30).Find(&rows)
	return rows,count,err
}
