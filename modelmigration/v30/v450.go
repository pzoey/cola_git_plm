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

// customerContactV450 is an external contact person of one customer.
type customerContactV450 struct {
	ID         int64     `xorm:"pk autoincr"`
	CustomerID int64     `xorm:"NOT NULL INDEX UNIQUE(customer_email)"`
	Name       string    `xorm:"VARCHAR(100) NOT NULL"`
	Email      string    `xorm:"VARCHAR(255) NOT NULL UNIQUE(customer_email)"`
	Phone      string    `xorm:"VARCHAR(50) NOT NULL DEFAULT ''"`
	Title      string    `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	Remark     string    `xorm:"VARCHAR(500) NOT NULL DEFAULT ''"`
	IsPrimary  bool      `xorm:"NOT NULL DEFAULT false"`
	SortOrder  int       `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt  time.Time `xorm:"created"`
	UpdatedAt  time.Time `xorm:"updated"`
}

func (customerContactV450) TableName() string { return "odm_customer_contact" }

// AddODMCustomerContact creates the customer contact table and drops the three
// single-contact columns of odm_customer. The contact list is the only source
// of customer contacts; the development stage keeps no backfill. Re-running is
// safe: an existing table and already dropped columns are skipped.
func AddODMCustomerContact(ctx context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(customerContactV450)); err != nil {
		return fmt.Errorf("同步客户联系人表失败: %w", err)
	}
	var drop []string
	for _, column := range []string{"contact_name", "contact_phone", "contact_email"} {
		exists, err := x.Dialect().IsColumnExist(x.DB(), ctx, "odm_customer", column)
		if err != nil {
			return err
		}
		if exists {
			drop = append(drop, column)
		}
	}
	if len(drop) == 0 {
		return nil
	}
	return base.EngineTransaction(x, func(sess base.Session) error {
		return base.DropTableColumns(sess, "odm_customer", drop...)
	})
}
