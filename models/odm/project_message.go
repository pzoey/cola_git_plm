// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"strings"
	"time"

	"gitea.dev/models/db"
)

const ProjectMessageStoragePrefix = "odm-project-messages/"

type ProjectMessageCategory struct {
	ID          int64  `xorm:"pk autoincr"`
	Code        string `xorm:"VARCHAR(64) NOT NULL UNIQUE" json:"code"`
	Name        string `xorm:"VARCHAR(255) NOT NULL" json:"name"`
	Description string `xorm:"TEXT" json:"description"`
	SortOrder   int    `xorm:"NOT NULL DEFAULT 0" json:"sort_order"`
	Enabled     bool   `xorm:"NOT NULL DEFAULT 1" json:"enabled"`
	RequiresAck bool   `xorm:"NOT NULL DEFAULT 0" json:"requires_ack"`
	UpdatedBy   int64
	CreatedAt   time.Time `xorm:"created"`
	UpdatedAt   time.Time `xorm:"updated"`
}

func (ProjectMessageCategory) TableName() string { return "odm_project_message_category" }

type ProjectMessage struct {
	ID                      int64     `xorm:"pk autoincr"`
	MessageID               string    `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	MessageNo               string    `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	ProjectID               int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SourceTaskID            int64     `xorm:"NOT NULL DEFAULT 0 INDEX"`
	SourceTaskCodeSnapshot  string    `xorm:"VARCHAR(64)"`
	SourceTaskTitleSnapshot string    `xorm:"VARCHAR(255)"`
	ExternalRequirementID   string    `xorm:"VARCHAR(36) INDEX"`
	ExternalRequirementNo   string    `xorm:"VARCHAR(100) INDEX"`
	CategoryCode            string    `xorm:"VARCHAR(64) INDEX"`
	CategoryNameSnapshot    string    `xorm:"VARCHAR(255)"`
	RequiresAckSnapshot     bool      `xorm:"NOT NULL DEFAULT 0"`
	Subject                 string    `xorm:"VARCHAR(255)"`
	Body                    string    `xorm:"LONGTEXT"`
	BodyFormat              string    `xorm:"VARCHAR(16)"`
	SenderEmail             string    `xorm:"VARCHAR(254)"`
	RecipientEmail          string    `xorm:"VARCHAR(254)"`
	Direction               string    `xorm:"VARCHAR(16) INDEX"`
	ReplyToMessageID        string    `xorm:"VARCHAR(36) INDEX"`
	PublishState            string    `xorm:"VARCHAR(24) INDEX"`
	SyncState               string    `xorm:"VARCHAR(32) INDEX"`
	PayloadHash             string    `xorm:"VARCHAR(64)"`
	AckState                string    `xorm:"VARCHAR(24)"`
	AckOccurredAt           time.Time `xorm:"DATETIME"`
	AckID                   string    `xorm:"VARCHAR(36)"`
	Revision                int64     `xorm:"NOT NULL DEFAULT 1"`
	CreatedBy               int64
	PublishedBy             int64
	SentAt                  time.Time `xorm:"DATETIME"`
	ReceivedAt              time.Time `xorm:"DATETIME"`
	CreatedAt               time.Time `xorm:"created INDEX"`
	UpdatedAt               time.Time `xorm:"updated"`
}

func (ProjectMessage) TableName() string { return "odm_project_message" }

type ProjectMessageAttachment struct {
	ID                    int64  `xorm:"pk autoincr"`
	AttachmentID          string `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	MessageID             string `xorm:"VARCHAR(36) NOT NULL INDEX"`
	ExternalRequirementID string `xorm:"VARCHAR(36) INDEX"`
	ProjectID             int64  `xorm:"INDEX"`
	StorageKey            string `xorm:"VARCHAR(255) NOT NULL UNIQUE"`
	Filename              string `xorm:"VARCHAR(255)"`
	MimeType              string `xorm:"VARCHAR(128)"`
	ByteSize              int64
	SHA256                string `xorm:"VARCHAR(64)"`
	SourceSystem          string `xorm:"VARCHAR(16)"`
	UploaderID            int64
	Selected              bool      `xorm:"NOT NULL DEFAULT 0"`
	ActorEmail            string    `xorm:"VARCHAR(254)"`
	State                 string    `xorm:"VARCHAR(24) INDEX"`
	ExpiresAt             int64     `xorm:"INDEX"`
	CreatedAt             time.Time `xorm:"created"`
	UpdatedAt             time.Time `xorm:"updated"`
}

func (ProjectMessageAttachment) TableName() string { return "odm_project_message_attachment" }

type ProjectMessageAck struct {
	ID          int64     `xorm:"pk autoincr"`
	AckID       string    `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	MessageID   string    `xorm:"VARCHAR(36) NOT NULL INDEX"`
	ActorEmail  string    `xorm:"VARCHAR(254)"`
	Action      string    `xorm:"VARCHAR(24)"`
	Comment     string    `xorm:"TEXT"`
	PayloadHash string    `xorm:"VARCHAR(64)"`
	OccurredAt  time.Time `xorm:"DATETIME"`
	CreatedAt   time.Time `xorm:"created"`
}

func (ProjectMessageAck) TableName() string { return "odm_project_message_ack" }

// Exchange is a durable inbox/outbox. LeaseToken makes stale workers unable to commit.
type ProjectMessageExchange struct {
	ID             int64     `xorm:"pk autoincr"`
	EventID        string    `xorm:"VARCHAR(36) NOT NULL UNIQUE"`
	MessageID      string    `xorm:"VARCHAR(36) INDEX"`
	EventType      string    `xorm:"VARCHAR(32)"`
	SourceSystem   string    `xorm:"VARCHAR(16)"`
	TargetSystem   string    `xorm:"VARCHAR(16)"`
	Direction      string    `xorm:"VARCHAR(16) INDEX"`
	Payload        string    `xorm:"LONGTEXT"`
	PayloadHash    string    `xorm:"VARCHAR(64)"`
	State          string    `xorm:"VARCHAR(32) INDEX(exchange_due)"`
	Attempts       int       `xorm:"NOT NULL DEFAULT 0"`
	NextRetryAt    int64     `xorm:"INDEX(exchange_due)"`
	LeaseUntil     int64     `xorm:"NOT NULL DEFAULT 0"`
	LeaseToken     string    `xorm:"VARCHAR(36)"`
	AwaitingRemote bool      `xorm:"NOT NULL DEFAULT 0"`
	LastError      string    `xorm:"TEXT"`
	CreatedAt      time.Time `xorm:"created"`
	UpdatedAt      time.Time `xorm:"updated"`
}

func (ProjectMessageExchange) TableName() string { return "odm_project_message_exchange" }

// ExternalRequirement is a minimal identity mapping, not a copy of Website requirements.
type ProjectExternalRequirement struct {
	ID            int64  `xorm:"pk autoincr"`
	SourceSystem  string `xorm:"VARCHAR(16) NOT NULL UNIQUE(portal_requirement)"`
	RequirementID string `xorm:"VARCHAR(36) NOT NULL UNIQUE(portal_requirement)"`
	RequirementNo string `xorm:"VARCHAR(100) NOT NULL"`
	CustomerEmail string `xorm:"VARCHAR(254) NOT NULL"`
	ProjectID     int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	HasSubmission bool   `xorm:"NOT NULL DEFAULT 0"`
	Revision      int64  `xorm:"NOT NULL DEFAULT 1"`
	LastError     string `xorm:"TEXT"`
	LinkedBy      int64
	CreatedAt     time.Time `xorm:"created"`
	UpdatedAt     time.Time `xorm:"updated"`
}

func (ProjectExternalRequirement) TableName() string { return "odm_project_external_requirement" }

type ProjectMessageNonce struct {
	ID        int64  `xorm:"pk autoincr"`
	NonceHash string `xorm:"VARCHAR(64) NOT NULL UNIQUE"`
	ExpiresAt int64  `xorm:"INDEX"`
}

func (ProjectMessageNonce) TableName() string { return "odm_project_message_nonce" }

type ProjectMessageAudit struct {
	ID        int64  `xorm:"pk autoincr"`
	MessageID string `xorm:"VARCHAR(36) INDEX"`
	ProjectID int64  `xorm:"INDEX"`
	ActorID   int64
	Action    string    `xorm:"VARCHAR(64)"`
	Detail    string    `xorm:"TEXT"`
	CreatedAt time.Time `xorm:"created"`
}

func (ProjectMessageAudit) TableName() string { return "odm_project_message_audit" }

func init() {
	db.RegisterModel(new(ProjectMessageCategory))
	db.RegisterModel(new(ProjectMessage))
	db.RegisterModel(new(ProjectMessageAttachment))
	db.RegisterModel(new(ProjectMessageAck))
	db.RegisterModel(new(ProjectMessageExchange))
	db.RegisterModel(new(ProjectExternalRequirement))
	db.RegisterModel(new(ProjectMessageNonce))
	db.RegisterModel(new(ProjectMessageAudit))
}

// MessageAttachmentStorageExists is used by doctor. Exact keys, including uploading
// reservations, protect active uploads; unknown files are kept through a grace period.
func MessageAttachmentStorageExists(ctx context.Context, key string, modified time.Time) (bool, error) {
	if !strings.HasPrefix(key, ProjectMessageStoragePrefix) {
		return false, nil
	}
	exists, err := db.GetEngine(ctx).Where("storage_key = ?", key).Exist(new(ProjectMessageAttachment))
	if err != nil {
		return false, err
	}
	return exists || modified.After(time.Now().Add(-24*time.Hour)), nil
}
