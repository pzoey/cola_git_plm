// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
)

const (
	CustomerImportStatusDraft     = "draft"
	CustomerImportStatusCompleted = "completed"
	CustomerImportStatusFailed    = "failed"

	CustomerImportRowPending = "pending"
	CustomerImportRowSuccess = "success"
	CustomerImportRowSkipped = "skipped"
	CustomerImportRowFailed  = "failed"

	// CustomerExternalSourceLegacy is the source key of ids coming from the old
	// PLM system. External IDs are never written into customer fields.
	CustomerExternalSourceLegacy = "legacy_plm"
)

// CustomerImportBatch records one upload attempt: who imported which file, with
// which column mapping and what the per-row result was. It also serializes the
// write step so the same upload cannot be executed twice.
type CustomerImportBatch struct {
	ID int64 `xorm:"pk autoincr"`

	BatchNo  string `xorm:"VARCHAR(40) NOT NULL UNIQUE"`
	FileName string `xorm:"VARCHAR(255)"`
	FileSize int64  `xorm:"NOT NULL DEFAULT 0"`
	// FileHash is the sha256 of the uploaded bytes and blocks importing the same
	// file twice after a completed batch.
	FileHash string `xorm:"VARCHAR(64) INDEX"`

	OperatorID   int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`
	OperatorName string `xorm:"VARCHAR(255)"`

	// MappingJSON stores the confirmed header -> field mapping and
	// OwnerMapJSON the manual owner name -> user id choices of the preview step.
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

func (CustomerImportBatch) TableName() string {
	return "odm_customer_import_batch"
}

// CustomerImportRow keeps the raw values of one source row plus its result, so
// the result page can show exactly why a row was skipped or failed.
type CustomerImportRow struct {
	ID int64 `xorm:"pk autoincr"`

	BatchID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	RowNo   int   `xorm:"NOT NULL DEFAULT 0"`

	// RawData is the header -> cell JSON of the source row.
	RawData string `xorm:"TEXT"`

	ExternalID   string `xorm:"VARCHAR(100) INDEX"`
	CustomerCode string `xorm:"VARCHAR(100) INDEX"`
	CustomerName string `xorm:"VARCHAR(255)"`

	Status     string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'pending'"`
	Message    string `xorm:"TEXT"`
	CustomerID int64  `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
}

func (CustomerImportRow) TableName() string {
	return "odm_customer_import_row"
}

// CustomerExternalIDMap keeps the mapping from a foreign system id to the PLM
// customer, so re-imports can recognise previously imported customers without
// polluting the customer table.
type CustomerExternalIDMap struct {
	ID int64 `xorm:"pk autoincr"`

	Source     string `xorm:"VARCHAR(50) NOT NULL UNIQUE(customer_external_id)"`
	ExternalID string `xorm:"VARCHAR(100) NOT NULL UNIQUE(customer_external_id)"`

	CustomerID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (CustomerExternalIDMap) TableName() string {
	return "odm_customer_external_id"
}

func init() {
	db.RegisterModel(new(CustomerImportBatch))
	db.RegisterModel(new(CustomerImportRow))
	db.RegisterModel(new(CustomerExternalIDMap))
}

func CreateCustomerImportBatch(ctx context.Context, batch *CustomerImportBatch) error {
	if batch == nil {
		return fmt.Errorf("导入批次不能为空")
	}
	if _, err := db.GetEngine(ctx).Insert(batch); err != nil {
		return fmt.Errorf("创建导入批次失败: %w", err)
	}
	return nil
}

func GetCustomerImportBatchByID(ctx context.Context, id int64) (*CustomerImportBatch, error) {
	if id <= 0 {
		return nil, fmt.Errorf("导入批次不正确")
	}
	batch := new(CustomerImportBatch)
	has, err := db.GetEngine(ctx).ID(id).Get(batch)
	if err != nil {
		return nil, fmt.Errorf("读取导入批次失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("导入批次不存在")
	}
	return batch, nil
}

// GetCustomerImportBatchByNo resolves the batch number used in URLs.
func GetCustomerImportBatchByNo(ctx context.Context, batchNo string) (*CustomerImportBatch, error) {
	batchNo = strings.TrimSpace(batchNo)
	if batchNo == "" {
		return nil, fmt.Errorf("导入批次不存在")
	}
	batch := new(CustomerImportBatch)
	has, err := db.GetEngine(ctx).Where("batch_no = ?", batchNo).Get(batch)
	if err != nil {
		return nil, fmt.Errorf("读取导入批次失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("导入批次不存在")
	}
	return batch, nil
}

// FindCompletedImportBatchByHash is the duplicate-execution guard: the same
// file cannot be imported twice once a batch completed successfully.
func FindCompletedImportBatchByHash(ctx context.Context, fileHash string) (*CustomerImportBatch, error) {
	fileHash = strings.TrimSpace(fileHash)
	if fileHash == "" {
		return nil, nil
	}
	batch := new(CustomerImportBatch)
	has, err := db.GetEngine(ctx).
		Where("file_hash = ?", fileHash).
		And("status = ?", CustomerImportStatusCompleted).
		Desc("id").
		Get(batch)
	if err != nil {
		return nil, fmt.Errorf("检查导入批次失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return batch, nil
}

func ListCustomerImportBatches(ctx context.Context, limit int) ([]*CustomerImportBatch, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	batches := make([]*CustomerImportBatch, 0, limit)
	if err := db.GetEngine(ctx).Desc("id").Limit(limit).Find(&batches); err != nil {
		return nil, fmt.Errorf("读取导入批次失败: %w", err)
	}
	return batches, nil
}

// UpdateCustomerImportBatch persists the preview mapping and the final result
// counters. Status changes are guarded by the caller inside a transaction.
func UpdateCustomerImportBatch(ctx context.Context, batch *CustomerImportBatch) error {
	if batch == nil || batch.ID <= 0 {
		return fmt.Errorf("导入批次不正确")
	}
	_, err := db.GetEngine(ctx).
		ID(batch.ID).
		Cols("mapping_json", "owner_map_json", "status", "total_rows", "create_count", "skip_count", "fail_count", "message", "finished_at").
		Update(batch)
	if err != nil {
		return fmt.Errorf("更新导入批次失败: %w", err)
	}
	return nil
}

// ClaimCustomerImportBatch flips a draft batch to the executing state inside the
// import transaction. A batch that is no longer draft cannot be executed again.
func ClaimCustomerImportBatch(ctx context.Context, id int64) (bool, error) {
	affected, err := db.GetEngine(ctx).
		ID(id).
		Where("status = ?", CustomerImportStatusDraft).
		Cols("status").
		Update(&CustomerImportBatch{Status: CustomerImportStatusCompleted})
	if err != nil {
		return false, fmt.Errorf("锁定导入批次失败: %w", err)
	}
	return affected > 0, nil
}

func CreateCustomerImportRows(ctx context.Context, rows []*CustomerImportRow) error {
	if len(rows) == 0 {
		return nil
	}
	if _, err := db.GetEngine(ctx).Insert(rows); err != nil {
		return fmt.Errorf("保存导入预览行失败: %w", err)
	}
	return nil
}

func ListCustomerImportRows(ctx context.Context, batchID int64, limit int) ([]*CustomerImportRow, error) {
	if batchID <= 0 {
		return nil, fmt.Errorf("导入批次不正确")
	}
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows := make([]*CustomerImportRow, 0, limit)
	if err := db.GetEngine(ctx).
		Where("batch_id = ?", batchID).
		Asc("row_no").
		Limit(limit).
		Find(&rows); err != nil {
		return nil, fmt.Errorf("读取导入结果失败: %w", err)
	}
	return rows, nil
}

func UpdateCustomerImportRow(ctx context.Context, row *CustomerImportRow) error {
	if row == nil || row.ID <= 0 {
		return fmt.Errorf("导入行不正确")
	}
	_, err := db.GetEngine(ctx).
		ID(row.ID).
		Cols("status", "message", "customer_id").
		Update(row)
	if err != nil {
		return fmt.Errorf("更新导入结果失败: %w", err)
	}
	return nil
}

// GetCustomerByExternalID resolves a previously imported customer.
func GetCustomerByExternalID(ctx context.Context, source, externalID string) (*Customer, error) {
	externalID = strings.TrimSpace(externalID)
	if externalID == "" {
		return nil, nil
	}
	mapping := new(CustomerExternalIDMap)
	has, err := db.GetEngine(ctx).
		Where("source = ?", source).
		And("external_id = ?", externalID).
		Get(mapping)
	if err != nil {
		return nil, fmt.Errorf("读取客户外部ID映射失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	customer, err := GetCustomerByID(ctx, mapping.CustomerID)
	if err != nil {
		// A dangling mapping must not block the import; the row falls back to
		// code / name duplicate detection.
		return nil, nil
	}
	return customer, nil
}

func CreateCustomerExternalIDMap(ctx context.Context, source, externalID string, customerID int64) error {
	externalID = strings.TrimSpace(externalID)
	if externalID == "" || customerID <= 0 {
		return nil
	}
	_, err := db.GetEngine(ctx).Insert(&CustomerExternalIDMap{
		Source:     source,
		ExternalID: externalID,
		CustomerID: customerID,
	})
	if err != nil {
		if IsDuplicatedKeyError(err) {
			return fmt.Errorf("外部ID已被其他客户占用: %s", externalID)
		}
		return fmt.Errorf("保存客户外部ID映射失败: %w", err)
	}
	return nil
}
