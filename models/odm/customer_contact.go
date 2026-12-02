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

// CustomerContact is an external contact person of one customer. It is not a
// system user: owners and team members are internal staff, contacts are the
// customer's own people. Email is stored lower-case and is unique per customer.
type CustomerContact struct {
	ID         int64  `xorm:"pk autoincr"`
	CustomerID int64  `xorm:"NOT NULL INDEX UNIQUE(customer_email)"`
	Name       string `xorm:"VARCHAR(100) NOT NULL"`
	Email      string `xorm:"VARCHAR(255) NOT NULL UNIQUE(customer_email)"`
	Phone      string `xorm:"VARCHAR(50) NOT NULL DEFAULT ''"`
	Title      string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	Remark     string `xorm:"VARCHAR(500) NOT NULL DEFAULT ''"`
	IsPrimary  bool   `xorm:"NOT NULL DEFAULT false"`
	SortOrder  int    `xorm:"NOT NULL DEFAULT 0"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (CustomerContact) TableName() string { return "odm_customer_contact" }

func init() {
	db.RegisterModel(new(CustomerContact))
}

// ListCustomerContacts returns the contacts of a customer, primary first.
func ListCustomerContacts(ctx context.Context, customerID int64) ([]*CustomerContact, error) {
	items := make([]*CustomerContact, 0)
	err := db.GetEngine(ctx).Where("customer_id = ?", customerID).
		Desc("is_primary").Asc("sort_order").Asc("id").Find(&items)
	if err != nil {
		return nil, fmt.Errorf("查询客户联系人失败: %w", err)
	}
	return items, nil
}

func GetCustomerContact(ctx context.Context, customerID, id int64) (*CustomerContact, error) {
	item := new(CustomerContact)
	has, err := db.GetEngine(ctx).Where("id = ? AND customer_id = ?", id, customerID).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询客户联系人失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("客户联系人不存在")
	}
	return item, nil
}

// GetPrimaryCustomerContact returns the primary contact or nil when the
// customer has none.
func GetPrimaryCustomerContact(ctx context.Context, customerID int64) (*CustomerContact, error) {
	if customerID <= 0 {
		return nil, nil
	}
	item := new(CustomerContact)
	has, err := db.GetEngine(ctx).Where("customer_id = ? AND is_primary = ?", customerID, true).Get(item)
	if err != nil {
		return nil, fmt.Errorf("查询主联系人失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return item, nil
}

// LoadPrimaryContacts fills Customer.PrimaryContact for a page of customers.
func LoadPrimaryContacts(ctx context.Context, customers []*Customer) error {
	if len(customers) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(customers))
	for _, c := range customers {
		ids = append(ids, c.ID)
	}
	items := make([]*CustomerContact, 0)
	if err := db.GetEngine(ctx).Where("is_primary = ?", true).In("customer_id", ids).Find(&items); err != nil {
		return fmt.Errorf("查询主联系人失败: %w", err)
	}
	byCustomer := make(map[int64]*CustomerContact, len(items))
	for _, item := range items {
		byCustomer[item.CustomerID] = item
	}
	for _, c := range customers {
		c.PrimaryContact = byCustomer[c.ID]
	}
	return nil
}

// CustomerContactEmailExists is a case-insensitive check; excludeID skips the
// contact being edited.
func CustomerContactEmailExists(ctx context.Context, customerID int64, email string, excludeID int64) (bool, error) {
	return db.GetEngine(ctx).Where("customer_id = ? AND email = ? AND id <> ?",
		customerID, strings.ToLower(strings.TrimSpace(email)), excludeID).Exist(new(CustomerContact))
}
