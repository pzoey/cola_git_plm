// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

type mailAIResultV477 struct {
	ID            int64     `xorm:"pk autoincr"`
	UserID        int64     `xorm:"NOT NULL INDEX(mail_ai_scope)"`
	AccountID     int64     `xorm:"NOT NULL INDEX(mail_ai_scope)"`
	MessageID     int64     `xorm:"NOT NULL INDEX(mail_ai_scope)"`
	Kind          string    `xorm:"VARCHAR(32) NOT NULL INDEX(mail_ai_scope)"`
	LeadID        int64     `xorm:"NOT NULL DEFAULT 0 INDEX(mail_ai_scope)"`
	InteractionID int64     `xorm:"NOT NULL UNIQUE"`
	ResultJSON    string    `xorm:"LONGTEXT"`
	CreatedAt     time.Time `xorm:"created"`
}

func (mailAIResultV477) TableName() string { return "odm_mail_ai_result" }

func AddODMMailAIResults(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(mailAIResultV477))
	return err
}
