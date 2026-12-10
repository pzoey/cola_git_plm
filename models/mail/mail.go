// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

// Package mail contains personal mailbox data. Credentials are deliberately kept
// in a separate table that must never be granted to database/MCP readers.
package mail

import (
	"time"

	"gitea.dev/models/db"
)

type Account struct {
	ID                   int64  `xorm:"pk autoincr"`
	UserID               int64  `xorm:"NOT NULL INDEX"`
	Name                 string `xorm:"VARCHAR(100) NOT NULL"`
	Address              string `xorm:"VARCHAR(254) NOT NULL"`
	Provider             string `xorm:"VARCHAR(20) NOT NULL"`
	IMAPHost             string `xorm:"VARCHAR(253)"`
	IMAPPort             int
	IMAPSecurity         string `xorm:"VARCHAR(16)"`
	IMAPUsername         string `xorm:"VARCHAR(254)"`
	IMAPEnabled          bool
	SMTPHost             string `xorm:"VARCHAR(253)"`
	SMTPPort             int
	SMTPSecurity         string `xorm:"VARCHAR(16)"`
	SMTPUsername         string `xorm:"VARCHAR(254)"`
	SMTPEnabled          bool
	AutoReceive          bool
	AutoRequirementSince *time.Time `xorm:"DATETIME"`
	IntervalMinutes      int        `xorm:"NOT NULL DEFAULT 5"`
	SyncKey              string     `xorm:"VARCHAR(36) NOT NULL"`
	UIDValidity          int64
	LastUID              int64
	LastReceiveUnix      int64
	LastResult           string `xorm:"VARCHAR(500)"`
	NextReceiveUnix      int64  `xorm:"INDEX"`
	ReceiveLeaseUntil    int64
	ReceiveLeaseToken    string    `xorm:"VARCHAR(36)"`
	Revision             int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt            time.Time `xorm:"created"`
	UpdatedAt            time.Time `xorm:"updated"`
}

func (Account) TableName() string { return "odm_mail_account" }

type Credential struct {
	AccountID  int64  `xorm:"pk" json:"-"`
	IMAPCipher string `xorm:"TEXT" json:"-"`
	SMTPCipher string `xorm:"TEXT" json:"-"`
}

func (Credential) TableName() string { return "odm_mail_credential" }

// MessageReferenceColumn is the column created by migration 476 for ReferenceIDs.
const MessageReferenceColumn = "reference_i_ds"

type Message struct {
	ID        int64 `xorm:"pk autoincr"`
	UserID    int64 `xorm:"NOT NULL INDEX"`
	AccountID int64 `xorm:"NOT NULL UNIQUE(mail_identity) INDEX"`
	// Incoming: in:<sync-key>:<UIDVALIDITY>:<UID>; outgoing: out:<form-token>.
	UniqueKey        string `xorm:"VARCHAR(120) NOT NULL UNIQUE(mail_identity)"`
	UIDValidity      int64
	UID              int64
	MessageID        string `xorm:"TEXT"`
	ReplyTo          string `xorm:"TEXT"`
	InReplyTo        string `xorm:"TEXT"`
	ReferenceIDs     string `xorm:"'reference_i_ds' TEXT"`
	FromAddress      string `xorm:"TEXT"`
	ToAddresses      string `xorm:"TEXT"`
	CcAddresses      string `xorm:"TEXT"`
	Subject          string `xorm:"TEXT"`
	TextBody         string `xorm:"LONGTEXT"`
	HTMLBody         string `xorm:"LONGTEXT"`
	SentAt           time.Time
	ReceivedAt       time.Time
	Direction        string `xorm:"VARCHAR(8) NOT NULL INDEX"`
	IsRead           bool
	Starred          bool `xorm:"NOT NULL DEFAULT false"`
	Archived         bool `xorm:"NOT NULL DEFAULT false"`
	Trashed          bool `xorm:"NOT NULL DEFAULT false"`
	HasAttachments   bool
	Status           string `xorm:"VARCHAR(24) NOT NULL INDEX"`
	ProcessStatus    string `xorm:"VARCHAR(24) NOT NULL DEFAULT 'pending' INDEX"`
	ProcessUpdatedAt time.Time
	ErrorMessage     string    `xorm:"VARCHAR(500)"`
	RawUUID          string    `xorm:"VARCHAR(36)"`
	CreatedAt        time.Time `xorm:"created"`
	UpdatedAt        time.Time `xorm:"updated"`

	CustomerContactID  *int64     `xorm:"INDEX"`
	ContactConfirmedBy int64      `xorm:"NOT NULL DEFAULT 0"`
	ContactConfirmedAt *time.Time `xorm:"DATETIME"`
}

func (Message) TableName() string { return "odm_mail_message" }

type Attachment struct {
	ID        int64  `xorm:"pk autoincr"`
	MessageID int64  `xorm:"NOT NULL INDEX"`
	Name      string `xorm:"VARCHAR(255) NOT NULL"`
	MIMEType  string `xorm:"VARCHAR(255)"`
	Size      int64
	UUID      string `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	ContentID string `xorm:"TEXT"`
	IsInline  bool
}

func (Attachment) TableName() string { return "odm_mail_attachment" }

func init() {
	db.RegisterModel(new(Account))
	db.RegisterModel(new(Credential))
	db.RegisterModel(new(Message))
	db.RegisterModel(new(Attachment))
}

func (a *Account) LastReceiveTime() time.Time { return time.Unix(a.LastReceiveUnix, 0).Local() }
