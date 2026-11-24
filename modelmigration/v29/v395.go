// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"

	"gitea.dev/modelmigration/base"
)

type odmProjectExternalRequirementV395 struct{}
func (odmProjectExternalRequirementV395) TableName() string { return "odm_project_external_requirement" }

type odmProjectMessageV395 struct{}
func (odmProjectMessageV395) TableName() string { return "odm_project_message" }

type odmProjectMessageAckV395 struct{}
func (odmProjectMessageAckV395) TableName() string { return "odm_project_message_ack" }

type odmProjectMessageAttachmentV395 struct{}
func (odmProjectMessageAttachmentV395) TableName() string { return "odm_project_message_attachment" }

type odmProjectMessageAuditV395 struct{}
func (odmProjectMessageAuditV395) TableName() string { return "odm_project_message_audit" }

type odmProjectMessageCategoryV395 struct{}
func (odmProjectMessageCategoryV395) TableName() string { return "odm_project_message_category" }

type odmProjectMessageExchangeV395 struct{}
func (odmProjectMessageExchangeV395) TableName() string { return "odm_project_message_exchange" }

type odmProjectMessageNonceV395 struct{}
func (odmProjectMessageNonceV395) TableName() string { return "odm_project_message_nonce" }

// RemoveODMProjectMessaging drops the retired customer-message and portal tables.
// Personal mailbox data and internal requirement follow-ups are separate models.
func RemoveODMProjectMessaging(_ context.Context, x base.EngineMigration) error {
	tables := []any{
		new(odmProjectMessageAttachmentV395),
		new(odmProjectMessageAckV395),
		new(odmProjectMessageAuditV395),
		new(odmProjectMessageExchangeV395),
		new(odmProjectMessageNonceV395),
		new(odmProjectMessageCategoryV395),
		new(odmProjectMessageV395),
		new(odmProjectExternalRequirementV395),
	}
	for _, table := range tables {
		exists, err := x.IsTableExist(table)
		if err != nil {
			return err
		}
		if exists {
			if err := x.DropTables(table); err != nil {
				return err
			}
		}
	}
	return nil
}
