// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

// Frozen personal mailbox schema for migration 391.
package v29

import (
	"context"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type mailAccountV391 struct {
	ID                int64  `xorm:"pk autoincr"`
	UserID            int64  `xorm:"NOT NULL INDEX"`
	Name              string `xorm:"VARCHAR(100) NOT NULL"`
	Address           string `xorm:"VARCHAR(254) NOT NULL"`
	Provider          string `xorm:"VARCHAR(20) NOT NULL"`
	IMAPHost          string `xorm:"VARCHAR(253)"`
	IMAPPort          int
	IMAPSecurity      string `xorm:"VARCHAR(16)"`
	IMAPUsername      string `xorm:"VARCHAR(254)"`
	IMAPEnabled       bool
	SMTPHost          string `xorm:"VARCHAR(253)"`
	SMTPPort          int
	SMTPSecurity      string `xorm:"VARCHAR(16)"`
	SMTPUsername      string `xorm:"VARCHAR(254)"`
	SMTPEnabled       bool
	AutoReceive       bool
	IntervalMinutes   int    `xorm:"NOT NULL DEFAULT 5"`
	SyncKey           string `xorm:"VARCHAR(36) NOT NULL"`
	UIDValidity       int64
	LastUID           int64
	LastReceiveUnix   int64
	LastResult        string `xorm:"VARCHAR(500)"`
	NextReceiveUnix   int64  `xorm:"INDEX"`
	ReceiveLeaseUntil int64
	ReceiveLeaseToken string    `xorm:"VARCHAR(36)"`
	Revision          int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt         time.Time `xorm:"created"`
	UpdatedAt         time.Time `xorm:"updated"`
}

func (mailAccountV391) TableName() string { return "odm_mail_account" }

type mailCredentialV391 struct {
	AccountID  int64  `xorm:"pk" json:"-"`
	IMAPCipher string `xorm:"TEXT" json:"-"`
	SMTPCipher string `xorm:"TEXT" json:"-"`
}

func (mailCredentialV391) TableName() string { return "odm_mail_credential" }

type mailMessageV391 struct {
	ID        int64 `xorm:"pk autoincr"`
	UserID    int64 `xorm:"NOT NULL INDEX"`
	AccountID int64 `xorm:"NOT NULL UNIQUE(mail_identity) INDEX"`
	// Incoming: in:<sync-key>:<UIDVALIDITY>:<UID>; outgoing: out:<form-token>.
	UniqueKey      string `xorm:"VARCHAR(120) NOT NULL UNIQUE(mail_identity)"`
	UIDValidity    int64
	UID            int64
	MessageID      string `xorm:"TEXT"`
	InReplyTo      string `xorm:"TEXT"`
	FromAddress    string `xorm:"TEXT"`
	ToAddresses    string `xorm:"TEXT"`
	CcAddresses    string `xorm:"TEXT"`
	Subject        string `xorm:"TEXT"`
	TextBody       string `xorm:"LONGTEXT"`
	HTMLBody       string `xorm:"LONGTEXT"`
	SentAt         time.Time
	ReceivedAt     time.Time
	Direction      string `xorm:"VARCHAR(8) NOT NULL INDEX"`
	IsRead         bool
	HasAttachments bool
	Status         string    `xorm:"VARCHAR(24) NOT NULL INDEX"`
	ErrorMessage   string    `xorm:"VARCHAR(500)"`
	RawUUID        string    `xorm:"VARCHAR(36)"`
	CreatedAt      time.Time `xorm:"created"`
	UpdatedAt      time.Time `xorm:"updated"`
}

func (mailMessageV391) TableName() string { return "odm_mail_message" }

type mailAttachmentV391 struct {
	ID        int64  `xorm:"pk autoincr"`
	MessageID int64  `xorm:"NOT NULL INDEX"`
	Name      string `xorm:"VARCHAR(255) NOT NULL"`
	MIMEType  string `xorm:"VARCHAR(255)"`
	Size      int64
	UUID      string `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	ContentID string `xorm:"TEXT"`
	IsInline  bool
}

func (mailAttachmentV391) TableName() string { return "odm_mail_attachment" }

func AddPersonalMail(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(mailAccountV391), new(mailCredentialV391), new(mailMessageV391), new(mailAttachmentV391))
	return err
}
