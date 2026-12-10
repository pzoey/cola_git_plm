// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"
	"xorm.io/xorm"
)

// Draft is private to its owner and never participates in SMTP delivery state.
type mailDraftV475 struct {
	ID               int64     `xorm:"pk autoincr"`
	UserID           int64     `xorm:"NOT NULL INDEX"`
	AccountID        int64     `xorm:"NOT NULL INDEX"`
	Revision         int64     `xorm:"NOT NULL DEFAULT 1"`
	Token            string    `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	ToAddresses      string    `xorm:"TEXT"`
	CcAddresses      string    `xorm:"TEXT"`
	Subject          string    `xorm:"TEXT"`
	Body             string    `xorm:"LONGTEXT"`
	RichText         bool      `xorm:"NOT NULL DEFAULT false"`
	InReplyTo        string    `xorm:"TEXT"`
	ReplyMessageID   int64     `xorm:"NOT NULL DEFAULT 0"`
	ForwardMessageID int64     `xorm:"NOT NULL DEFAULT 0"`
	UpdatedAt        time.Time `xorm:"updated"`
}

func (mailDraftV475) TableName() string { return "odm_mail_draft" }

type mailDraftFileV475 struct {
	ID       int64  `xorm:"pk autoincr"`
	DraftID  int64  `xorm:"NOT NULL INDEX"`
	UUID     string `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	Name     string `xorm:"VARCHAR(255) NOT NULL"`
	MIMEType string `xorm:"VARCHAR(255) NOT NULL"`
	Size     int64
}

func (mailDraftFileV475) TableName() string { return "odm_mail_draft_file" }

type mailReplyToV475 struct {
	ReplyTo string `xorm:"TEXT"`
}

func (mailReplyToV475) TableName() string { return "odm_mail_message" }

func AddODMMailDrafts(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(mailDraftV475), new(mailDraftFileV475), new(mailReplyToV475))
	return err
}
