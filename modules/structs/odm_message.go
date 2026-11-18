// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package structs

import "time"

// PortalMessage contains no internal project/task/engineering fields.
type PortalMessage struct {
	MessageID        string             `json:"message_id"`
	RequirementID    string             `json:"requirement_id"`
	RequirementNo    string             `json:"requirement_no"`
	CategoryCode     string             `json:"category_code"`
	CategoryName     string             `json:"category_name"`
	RequiresAck      bool               `json:"requires_ack"`
	Subject          string             `json:"subject"`
	BodyFormat       string             `json:"body_format"`
	Body             string             `json:"body"`
	SenderEmail      string             `json:"sender_email"`
	RecipientEmail   string             `json:"recipient_email"`
	SentAt           time.Time          `json:"sent_at"`
	ReplyToMessageID string             `json:"reply_to_message_id,omitempty"`
	Attachments      []PortalAttachment `json:"attachments"`
}

type PortalAttachment struct {
	AttachmentID string `json:"attachment_id"`
	Filename     string `json:"filename"`
	MimeType     string `json:"mime_type"`
	Size         int64  `json:"size"`
	SHA256       string `json:"sha256"`
}

type PortalAck struct {
	AckID         string `json:"ack_id"`
	MessageID     string `json:"message_id"`
	RequirementID string `json:"requirement_id"`
	RequirementNo string `json:"requirement_no"`
	ActorEmail    string `json:"actor_email"`
	Action        string `json:"action"`
	Comment       string `json:"comment"`
}

type PortalEvent struct {
	SchemaVersion string         `json:"schema_version"`
	EventID       string         `json:"event_id"`
	EventType     string         `json:"event_type"`
	OccurredAt    time.Time      `json:"occurred_at"`
	Message       *PortalMessage `json:"message,omitempty"`
	Ack           *PortalAck     `json:"ack,omitempty"`
}

type PortalResult struct {
	EventID          string `json:"event_id"`
	MessageID        string `json:"message_id"`
	State            string `json:"state"`
	AttachmentsReady bool   `json:"attachments_ready"`
	ErrorCode        string `json:"error_code,omitempty"`
}

type PortalCategory struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int    `json:"sort_order"`
	Enabled     bool   `json:"enabled"`
	RequiresAck bool   `json:"requires_ack"`
}

type PortalCategoryList struct {
	SchemaVersion string           `json:"schema_version"`
	Version       string           `json:"version"`
	Categories    []PortalCategory `json:"categories"`
}

type PortalMessageList struct {
	Messages   []PortalMessage `json:"messages"`
	NextCursor int64           `json:"next_cursor"`
}

type PortalError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
