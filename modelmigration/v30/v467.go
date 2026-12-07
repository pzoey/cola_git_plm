// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type mailRequirementAccountV467 struct {
	AutoRequirementSince *time.Time `xorm:"DATETIME"`
}
func (mailRequirementAccountV467) TableName()string{return "odm_mail_account"}

type mailRequirementRunV467 struct {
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

func (mailRequirementRunV467) TableName() string {return "odm_mail_requirement_run"}

func AddMailRequirementAutomation(_ context.Context,x base.EngineMigration)error{
	_,err:=x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices:true},new(mailRequirementAccountV467),new(mailRequirementRunV467))
	return err
}
