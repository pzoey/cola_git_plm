// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type contactEmailV473 struct {
	Email string `xorm:"VARCHAR(255) NOT NULL UNIQUE(email)"`
}

func (contactEmailV473) TableName() string { return "odm_customer_contact" }

type mailContactV473 struct {
	CustomerContactID  *int64     `xorm:"INDEX"`
	ContactConfirmedBy int64      `xorm:"NOT NULL DEFAULT 0"`
	ContactConfirmedAt *time.Time `xorm:"DATETIME"`
}

func (mailContactV473) TableName() string { return "odm_mail_message" }

type mailLeadLinkV473 struct {
	ID        int64     `xorm:"pk autoincr"`
	MessageID int64     `xorm:"NOT NULL UNIQUE(message_lead)"`
	LeadID    int64     `xorm:"NOT NULL UNIQUE(message_lead) INDEX"`
	CreatedBy int64     `xorm:"NOT NULL"`
	CreatedAt time.Time `xorm:"created"`
}

func (mailLeadLinkV473) TableName() string { return "odm_mail_lead_link" }

func AddODMMailContactAndLeadLinks(_ context.Context, x base.EngineMigration) error {
	// Do not choose or merge contacts when upgrading a database with duplicate
	// addresses. The IDs are sufficient to locate the records without logging mail.
	duplicates, err := x.Query(`SELECT MIN(id) AS first_id, MAX(id) AS last_id
		FROM odm_customer_contact GROUP BY LOWER(TRIM(email)) HAVING COUNT(*) > 1 LIMIT 1`)
	if err != nil {
		return fmt.Errorf("检查客户联系人邮箱唯一性失败: %w", err)
	}
	if len(duplicates) > 0 {
		return fmt.Errorf("联系人 #%s 和 #%s 的邮箱重复，请在升级前维护为全库唯一", duplicates[0]["first_id"], duplicates[0]["last_id"])
	}
	// Contact writes already store normalized addresses. Normalize older
	// imported rows only after the collision check so they remain searchable.
	if _, err := x.Exec("UPDATE odm_customer_contact SET email = LOWER(TRIM(email))"); err != nil {
		return fmt.Errorf("规范化客户联系人邮箱失败: %w", err)
	}
	_, err = x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(contactEmailV473), new(mailContactV473), new(mailLeadLinkV473))
	return err
}
