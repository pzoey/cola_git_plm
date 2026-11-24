// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import "gitea.dev/models/db"

// The primary key includes the actor and operation via the hash, keeping retry keys
// independent across accounts and operations. Only the digest and result ID are stored.
type MCPRequestReceipt struct {
	Key      string `xorm:"'receipt_key' VARCHAR(64) pk"`
	Digest   string `xorm:"VARCHAR(64) NOT NULL"`
	ResultID int64  `xorm:"NOT NULL"`
}

func (MCPRequestReceipt) TableName() string { return "odm_mcp_request_receipt" }

func init() { db.RegisterModel(new(MCPRequestReceipt)) }
