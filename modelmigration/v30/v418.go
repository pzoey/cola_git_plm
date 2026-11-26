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

// customerV418 is the snapshot of odm_customer after the customer profile
// extension. It repeats every existing column so Sync2 only adds the new ones.
type customerV418 struct {
	ID int64 `xorm:"pk autoincr"`

	CustomerCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	CustomerName string `xorm:"VARCHAR(255) NOT NULL"`
	Country      string `xorm:"VARCHAR(100)"`
	ContactName  string `xorm:"VARCHAR(100)"`
	ContactPhone string `xorm:"VARCHAR(50)"`
	ContactEmail string `xorm:"VARCHAR(255)"`
	Address      string `xorm:"VARCHAR(500)"`
	OwnerID      int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`

	CustomerShortName string `xorm:"VARCHAR(100)"`
	CustomerType      string `xorm:"VARCHAR(100) INDEX"`
	CooperationStatus string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	Market             string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Scale              string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	CustomerNature    string `xorm:"VARCHAR(50)"`
	Industry          string `xorm:"VARCHAR(100) INDEX"`
	Website           string `xorm:"VARCHAR(255)"`
	Province          string `xorm:"VARCHAR(100)"`
	City              string `xorm:"VARCHAR(100)"`

	CustomerLevel   string `xorm:"VARCHAR(50) INDEX"`
	EnterpriseScale string `xorm:"VARCHAR(50)"`

	AnnualRevenueFen        int64  `xorm:"NOT NULL DEFAULT 0"`
	EmployeeCount           int64  `xorm:"NOT NULL DEFAULT 0"`
	AnnualPurchaseAmountFen int64  `xorm:"NOT NULL DEFAULT 0"`
	AnnualPurchaseQuantity  int64  `xorm:"NOT NULL DEFAULT 0"`
	CooperationYears        int64  `xorm:"NOT NULL DEFAULT 0"`
	MajorSuppliers          string `xorm:"VARCHAR(1000)"`
	MajorPurchaseCategories string `xorm:"VARCHAR(500)"`

	Source      string `xorm:"VARCHAR(50) INDEX"`
	SalesRegion string `xorm:"VARCHAR(100) INDEX"`

	ParentID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`

	Status string `xorm:"VARCHAR(20) NOT NULL"`
	Remark string `xorm:"TEXT"`

	IsApproved bool `xorm:"NOT NULL DEFAULT true"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (customerV418) TableName() string { return "odm_customer" }

// AddODMCustomerProfile adds the customer profile fields. All new columns are
// nullable or defaulted so existing rows stay valid; the approval state is not
// touched by this migration.
func AddODMCustomerProfile(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true},
		new(customerV418),
	); err != nil {
		return fmt.Errorf("同步客户档案字段失败: %w", err)
	}
	return nil
}
