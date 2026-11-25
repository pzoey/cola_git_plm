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

// Business change operations.
const (
	BusinessChangeCreate = "create"
	BusinessChangeUpdate = "update"
	BusinessChangeDelete = "delete"
)

// BusinessChangeRetention is how long a change record is kept. The daily cron
// task deletes rows whose expire_at has passed.
const BusinessChangeRetention = 30 * 24 * time.Hour

// BusinessChangeRecord is the generic field-level change history of one business
// record. It stores the changed field list plus the compact before/after
// snapshots so the page never has to reconstruct history from two full copies.
type BusinessChangeRecord struct {
	ID int64 `xorm:"pk autoincr"`

	BusinessType string `xorm:"VARCHAR(100) NOT NULL INDEX(business_change_object)"`
	BusinessID   int64  `xorm:"NOT NULL DEFAULT 0 INDEX(business_change_object)"`

	Operation    string `xorm:"VARCHAR(20) NOT NULL"`
	OperatorID   int64  `xorm:"NOT NULL DEFAULT 0"`
	OperatorName string `xorm:"VARCHAR(255)"`

	// ChangedFields is a JSON array of {"field","before","after"}.
	ChangedFields string `xorm:"TEXT"`
	// SnapshotBefore / SnapshotAfter hold the sanitized JSON of the record.
	SnapshotBefore string `xorm:"TEXT"`
	SnapshotAfter  string `xorm:"TEXT"`

	TraceID  string    `xorm:"VARCHAR(64) INDEX"`
	ExpireAt time.Time `xorm:"INDEX"`

	CreatedAt time.Time `xorm:"created"`
}

func (BusinessChangeRecord) TableName() string { return "odm_business_change_record" }

func init() {
	db.RegisterModel(new(BusinessChangeRecord))
}

// BusinessChangeListOptions drives one record's history page.
type BusinessChangeListOptions struct {
	BusinessType string
	BusinessID   int64
	Operation    string
	Keyword      string
	Page         int
	PageSize     int
}

func ListBusinessChangeRecords(ctx context.Context, opts BusinessChangeListOptions) ([]*BusinessChangeRecord, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}

	countQuery := db.GetEngine(ctx).Table("odm_business_change_record")
	listQuery := db.GetEngine(ctx).Table("odm_business_change_record")

	if type_ := strings.TrimSpace(opts.BusinessType); type_ != "" {
		countQuery = countQuery.And("business_type = ?", type_)
		listQuery = listQuery.And("business_type = ?", type_)
	}
	if opts.BusinessID > 0 {
		countQuery = countQuery.And("business_id = ?", opts.BusinessID)
		listQuery = listQuery.And("business_id = ?", opts.BusinessID)
	}
	if operation := strings.TrimSpace(opts.Operation); operation != "" {
		countQuery = countQuery.And("operation = ?", operation)
		listQuery = listQuery.And("operation = ?", operation)
	}
	if keyword := strings.TrimSpace(opts.Keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		condition := "(LOWER(business_type) LIKE ? OR LOWER(changed_fields) LIKE ? OR LOWER(operator_name) LIKE ?)"
		countQuery = countQuery.Where(condition, like, like, like)
		listQuery = listQuery.Where(condition, like, like, like)
	}

	total, err := countQuery.Count(new(BusinessChangeRecord))
	if err != nil {
		return nil, 0, fmt.Errorf("统计变更历史失败: %w", err)
	}

	items := make([]*BusinessChangeRecord, 0, opts.PageSize)
	if err := listQuery.
		OrderBy("id DESC").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).
		Find(&items); err != nil {
		return nil, 0, fmt.Errorf("查询变更历史失败: %w", err)
	}
	return items, total, nil
}

func CreateBusinessChangeRecord(ctx context.Context, item *BusinessChangeRecord) error {
	if item == nil {
		return fmt.Errorf("变更记录不能为空")
	}
	if _, err := db.GetEngine(ctx).Insert(item); err != nil {
		return fmt.Errorf("CreateBusinessChangeRecord: %w", err)
	}
	return nil
}

// DeleteExpiredBusinessChangeRecords removes the records past their retention
// window and returns how many rows were deleted.
func DeleteExpiredBusinessChangeRecords(ctx context.Context, now time.Time) (int64, error) {
	affected, err := db.GetEngine(ctx).
		Where("expire_at < ?", now).
		Delete(new(BusinessChangeRecord))
	if err != nil {
		return 0, fmt.Errorf("清理过期变更历史失败: %w", err)
	}
	return affected, nil
}

// CountBusinessChangeRecords returns the remaining rows, used by the cleanup log.
func CountBusinessChangeRecords(ctx context.Context) (int64, error) {
	return db.GetEngine(ctx).Count(new(BusinessChangeRecord))
}
