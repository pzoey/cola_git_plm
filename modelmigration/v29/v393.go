// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type mcpRequestReceiptV393 struct {
	Key      string `xorm:"'receipt_key' VARCHAR(64) pk"`
	Digest   string `xorm:"VARCHAR(64) NOT NULL"`
	ResultID int64  `xorm:"NOT NULL"`
}

func (mcpRequestReceiptV393) TableName() string { return "odm_mcp_request_receipt" }

func AddMCPRequestReceipts(_ context.Context, x base.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true, IgnoreConstrains: true}, new(mcpRequestReceiptV393))
	return err
}
