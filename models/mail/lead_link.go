// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package mail

import (
	"context"
	"time"

	"gitea.dev/models/db"
)

// LeadLink relates a private mail message to a lead without copying the mail.
type LeadLink struct {
	ID        int64     `xorm:"pk autoincr"`
	MessageID int64     `xorm:"NOT NULL UNIQUE(message_lead)"`
	LeadID    int64     `xorm:"NOT NULL UNIQUE(message_lead) INDEX"`
	CreatedBy int64     `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
}

func (LeadLink) TableName() string { return "odm_mail_lead_link" }

func init() { db.RegisterModel(new(LeadLink)) }

func ContactHasMatchedMail(ctx context.Context, contactID int64) (bool, error) {
	return db.GetEngine(ctx).Where("customer_contact_id = ?", contactID).Exist(new(Message))
}

func CustomerHasMatchedMail(ctx context.Context, customerID int64) (bool, error) {
	return db.GetEngine(ctx).Where("customer_contact_id IN (SELECT id FROM odm_customer_contact WHERE customer_id = ?)", customerID).Exist(new(Message))
}

func LeadHasMailLinks(ctx context.Context, leadID int64) (bool, error) {
	return db.GetEngine(ctx).Where("lead_id = ?", leadID).Exist(new(LeadLink))
}

func DeleteLeadLinks(ctx context.Context, leadID int64) error {
	_, err := db.GetEngine(ctx).Where("lead_id = ?", leadID).Delete(new(LeadLink))
	return err
}
