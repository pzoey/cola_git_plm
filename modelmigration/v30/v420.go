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

// customerImportBatchV420 records one customer import attempt.
type customerImportBatchV420 struct {
	ID int64 `xorm:"pk autoincr"`

	BatchNo  string `xorm:"VARCHAR(40) NOT NULL UNIQUE"`
	FileName string `xorm:"VARCHAR(255)"`
	FileSize int64  `xorm:"NOT NULL DEFAULT 0"`
	FileHash string `xorm:"VARCHAR(64) INDEX"`

	OperatorID   int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	OperatorName string `xorm:"VARCHAR(255)"`

	MappingJSON  string `xorm:"TEXT"`
	OwnerMapJSON string `xorm:"TEXT"`

	Status      string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'draft' INDEX"`
	TotalRows   int    `xorm:"NOT NULL DEFAULT 0"`
	CreateCount int    `xorm:"NOT NULL DEFAULT 0"`
	SkipCount   int    `xorm:"NOT NULL DEFAULT 0"`
	FailCount   int    `xorm:"NOT NULL DEFAULT 0"`

	Message string `xorm:"TEXT"`

	CreatedAt  time.Time  `xorm:"created"`
	UpdatedAt  time.Time  `xorm:"updated"`
	FinishedAt *time.Time `xorm:"DATETIME"`
}

func (customerImportBatchV420) TableName() string { return "odm_customer_import_batch" }

// customerImportRowV420 keeps the raw values and per-row result of one batch.
type customerImportRowV420 struct {
	ID int64 `xorm:"pk autoincr"`

	BatchID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	RowNo   int   `xorm:"NOT NULL DEFAULT 0"`

	RawData string `xorm:"TEXT"`

	ExternalID   string `xorm:"VARCHAR(100) INDEX"`
	CustomerCode string `xorm:"VARCHAR(100) INDEX"`
	CustomerName string `xorm:"VARCHAR(255)"`

	Status     string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'pending'"`
	Message    string `xorm:"TEXT"`
	CustomerID int64  `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
}

func (customerImportRowV420) TableName() string { return "odm_customer_import_row" }

// customerExternalIDV420 maps a foreign system id to a PLM customer so a
// re-import recognises the customer without storing the foreign id on it.
type customerExternalIDV420 struct {
	ID int64 `xorm:"pk autoincr"`

	Source     string `xorm:"VARCHAR(50) NOT NULL UNIQUE(customer_external_id)"`
	ExternalID string `xorm:"VARCHAR(100) NOT NULL UNIQUE(customer_external_id)"`

	CustomerID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (customerExternalIDV420) TableName() string { return "odm_customer_external_id" }

// AddODMCustomerImportTables creates the import batch, row result and external
// id mapping tables.
func AddODMCustomerImportTables(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(customerImportBatchV420),
		new(customerImportRowV420),
		new(customerExternalIDV420),
	); err != nil {
		return fmt.Errorf("同步客户导入表失败: %w", err)
	}
	return nil
}
