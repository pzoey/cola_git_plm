// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package mail

import (
	"time"

	"gitea.dev/models/db"
)

// AIResult is an owner-private snapshot of validated output, separate from
// the usage log. It never includes the provider exchange or a preview token.
type AIResult struct {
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

func (AIResult) TableName() string { return "odm_mail_ai_result" }

func init() { db.RegisterModel(new(AIResult)) }
