// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"

	"xorm.io/builder"
)

type Supplier struct {
	ID           int64     `xorm:"pk autoincr"`
	SupplierCode string    `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	SupplierName string    `xorm:"VARCHAR(255) NOT NULL"`
	Status       string    `xorm:"VARCHAR(20) NOT NULL"`
	Remark       string    `xorm:"TEXT"`
	IsApproved   bool      `xorm:"NOT NULL DEFAULT true"`
	CreatedAt    time.Time `xorm:"created"`
	UpdatedAt    time.Time `xorm:"updated"`
}

func (Supplier) TableName() string {
	return "odm_supplier"
}

func init() {
	db.RegisterModel(new(Supplier))
}

type SupplierListOptions struct {
	Keyword  string
	Status   string
	Page     int
	PageSize int
	// Scope is the unified data permission condition built by
	// services/odm.DataScopeCond.
	Scope builder.Cond
	// ListSpec carries the column header filters and sort.
	ListSpec
}

func ListSuppliers(ctx context.Context, opts SupplierListOptions) ([]*Supplier, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}

	countQuery := db.GetEngine(ctx).Table("odm_supplier")
	listQuery := db.GetEngine(ctx).Table("odm_supplier")

	if keyword := strings.TrimSpace(opts.Keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		condition := "(LOWER(supplier_code) LIKE ? OR LOWER(supplier_name) LIKE ?)"
		countQuery = countQuery.Where(condition, like, like)
		listQuery = listQuery.Where(condition, like, like)
	}

	if opts.Status != "" {
		countQuery = countQuery.And("status = ?", opts.Status)
		listQuery = listQuery.And("status = ?", opts.Status)
	}
	if opts.Scope != nil {
		countQuery = countQuery.Where(opts.Scope)
		listQuery = listQuery.Where(opts.Scope)
	}

	total, err := opts.ListSpec.Where(countQuery).Count(new(Supplier))
	if err != nil {
		return nil, 0, fmt.Errorf("ListSuppliers: count: %w", err)
	}

	suppliers := make([]*Supplier, 0)
	err = opts.ListSpec.Order(opts.ListSpec.Where(listQuery), "updated_at", "id").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).
		Find(&suppliers)
	if err != nil {
		return nil, 0, fmt.Errorf("ListSuppliers: query: %w", err)
	}

	return suppliers, total, nil
}

func GetSupplierByID(ctx context.Context, id int64) (*Supplier, error) {
	if id <= 0 {
		return nil, fmt.Errorf("供应商ID不正确")
	}

	supplier := new(Supplier)
	has, err := db.GetEngine(ctx).ID(id).Get(supplier)
	if err != nil {
		return nil, fmt.Errorf("GetSupplierByID: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("供应商不存在")
	}

	return supplier, nil
}

func CreateSupplier(ctx context.Context, supplier *Supplier) error {
	if supplier == nil {
		return fmt.Errorf("供应商信息不能为空")
	}

	_, err := db.GetEngine(ctx).Insert(supplier)
	if err != nil {
		return fmt.Errorf("CreateSupplier: %w", err)
	}
	return nil
}

func UpdateSupplier(ctx context.Context, supplier *Supplier) error {
	if supplier == nil || supplier.ID <= 0 {
		return fmt.Errorf("供应商信息不正确")
	}

	affected, err := db.GetEngine(ctx).
		ID(supplier.ID).
		Cols("supplier_name", "remark", "status").
		Update(supplier)
	if err != nil {
		return fmt.Errorf("UpdateSupplier: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("供应商不存在")
	}
	return nil
}

func UpdateSupplierStatus(ctx context.Context, id int64, status string) error {
	if id <= 0 || (status != "enabled" && status != "disabled") {
		return fmt.Errorf("供应商状态参数不正确")
	}

	affected, err := db.GetEngine(ctx).
		ID(id).
		Cols("status").
		Update(&Supplier{Status: status})
	if err != nil {
		return fmt.Errorf("UpdateSupplierStatus: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("供应商不存在")
	}
	return nil
}

func DeleteSupplier(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("供应商ID不正确")
	}

	affected, err := db.GetEngine(ctx).ID(id).Delete(new(Supplier))
	if err != nil {
		return fmt.Errorf("DeleteSupplier: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("供应商不存在")
	}
	return nil
}
