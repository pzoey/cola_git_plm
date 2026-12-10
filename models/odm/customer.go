// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"

	"xorm.io/builder"
)

type Customer struct {
	ID int64 `xorm:"pk autoincr"`

	CustomerCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	CustomerName string `xorm:"VARCHAR(255) NOT NULL"`
	Country      string `xorm:"VARCHAR(100)"`
	Address      string `xorm:"VARCHAR(500)"`
	OwnerID      int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`

	Status string `xorm:"VARCHAR(20) NOT NULL"`
	Remark string `xorm:"TEXT"`

	CustomerType      string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	CooperationStatus string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	Market            string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Scale             string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	CustomerGroup     string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	CustomerGrade     string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	CustomerSource    string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	CustomerNature    string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	Industry          string `xorm:"VARCHAR(64) NOT NULL DEFAULT ''"`
	Website           string `xorm:"VARCHAR(500) NOT NULL DEFAULT ''"`

	// IsApproved is owned by the approval service: a create starts unapproved
	// while an approval flow is enabled and becomes visible once approved.
	IsApproved bool `xorm:"NOT NULL DEFAULT true"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`

	// PrimaryContact is filled only by the list services for display and
	// export. It is not a column and is never part of a change snapshot.
	PrimaryContact   *CustomerContact  `xorm:"-" json:"-"`
	DictionaryLabels map[string]string `xorm:"-" json:"-"`
}

func (Customer) TableName() string {
	return "odm_customer"
}

func init() {
	db.RegisterModel(new(Customer))
}

type CustomerListOptions struct {
	Code         string
	Name         string
	ContactName  string
	ContactEmail string
	Keyword      string
	Status       string
	Page         int
	PageSize     int
	// Scope is the unified data permission condition of the caller. It is built
	// by services/odm.DataScopeCond and must be applied before counting.
	Scope builder.Cond
	// ListSpec is the column header filter and sort of the list page.
	ListSpec
}

func ListCustomers(ctx context.Context, opts CustomerListOptions) ([]*Customer, int64, error) {
	if opts.Page <= 0 {
		opts.Page = 1
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 20
	}

	countQuery := db.GetEngine(ctx).Table("odm_customer")
	listQuery := db.GetEngine(ctx).Table("odm_customer")

	if keyword := strings.TrimSpace(opts.Keyword); keyword != "" {
		like := "%" + strings.ToLower(keyword) + "%"
		condition := `(LOWER(customer_code) LIKE ? OR LOWER(customer_name) LIKE ? OR LOWER(country) LIKE ?
			OR country IN (SELECT item.code FROM odm_dictionary_item item JOIN odm_dictionary dictionary
				ON dictionary.id = item.dictionary_id WHERE dictionary.code = ? AND LOWER(item.label) LIKE ?)
			OR id IN (SELECT customer_id FROM odm_customer_contact WHERE LOWER(name) LIKE ?))`
		countQuery = countQuery.Where(condition, like, like, like, "country_region", like, like)
		listQuery = listQuery.Where(condition, like, like, like, "country_region", like, like)
	}

	if opts.Status != "" {
		countQuery = countQuery.And("status = ?", opts.Status)
		listQuery = listQuery.And("status = ?", opts.Status)
	}

	for _, filter := range []struct {
		column, value string
		exact         bool
	}{
		{"customer_code", opts.Code, true}, {"customer_name", opts.Name, false},
	} {
		if value := strings.ToLower(strings.TrimSpace(filter.value)); value != "" {
			condition := "LOWER(" + filter.column + ") = ?"
			if !filter.exact {
				condition = "LOWER(" + filter.column + ") LIKE ?"
				value = "%" + value + "%"
			}
			countQuery = countQuery.And(condition, value)
			listQuery = listQuery.And(condition, value)
		}
	}
	// Contact filters match any contact of the customer, not only the primary one.
	if value := strings.ToLower(strings.TrimSpace(opts.ContactName)); value != "" {
		condition := "id IN (SELECT customer_id FROM odm_customer_contact WHERE LOWER(name) LIKE ?)"
		countQuery = countQuery.And(condition, "%"+value+"%")
		listQuery = listQuery.And(condition, "%"+value+"%")
	}
	if value := strings.ToLower(strings.TrimSpace(opts.ContactEmail)); value != "" {
		condition := "id IN (SELECT customer_id FROM odm_customer_contact WHERE email = ?)"
		countQuery = countQuery.And(condition, value)
		listQuery = listQuery.And(condition, value)
	}
	if opts.Scope != nil {
		countQuery = countQuery.Where(opts.Scope)
		listQuery = listQuery.Where(opts.Scope)
	}
	countQuery = opts.ListSpec.Where(countQuery)
	listQuery = opts.ListSpec.Where(listQuery)
	total, err := countQuery.Count(new(Customer))
	if err != nil {
		return nil, 0, fmt.Errorf("ListCustomers: count: %w", err)
	}

	customers := make([]*Customer, 0)
	err = opts.ListSpec.Order(listQuery, "updated_at", "id").
		Limit(opts.PageSize, (opts.Page-1)*opts.PageSize).
		Find(&customers)
	if err != nil {
		return nil, 0, fmt.Errorf("ListCustomers: query: %w", err)
	}
	return customers, total, nil
}

func GetCustomerByID(ctx context.Context, id int64) (*Customer, error) {
	if id <= 0 {
		return nil, fmt.Errorf("客户ID不正确")
	}
	customer := new(Customer)
	has, err := db.GetEngine(ctx).ID(id).Get(customer)
	if err != nil {
		return nil, fmt.Errorf("GetCustomerByID: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("客户不存在")
	}
	return customer, nil
}

// GetCustomerByIDForUpdate coordinates relationship writes with deletion. A
// no-op write locks the row in MySQL/PostgreSQL and acquires SQLite's write lock,
// without changing business fields or the customer's update timestamp.
func GetCustomerByIDForUpdate(ctx context.Context, id int64) (*Customer, error) {
	if !db.InTransaction(ctx) || id <= 0 {
		return nil, fmt.Errorf("客户关系修改必须在有效事务内执行")
	}
	_, err := db.GetEngine(ctx).ID(id).SetExpr("id", "id").NoAutoTime().Update(new(Customer))
	if err != nil {
		return nil, fmt.Errorf("锁定客户关系失败: %w", err)
	}
	return GetCustomerByID(ctx, id)
}

func CreateCustomer(ctx context.Context, customer *Customer) error {
	if customer == nil {
		return fmt.Errorf("客户信息不能为空")
	}
	_, err := db.GetEngine(ctx).Insert(customer)
	if err != nil {
		return fmt.Errorf("CreateCustomer: %w", err)
	}
	return nil
}

func UpdateCustomer(ctx context.Context, customer *Customer) error {
	if customer == nil || customer.ID <= 0 {
		return fmt.Errorf("客户信息不正确")
	}
	affected, err := db.GetEngine(ctx).
		ID(customer.ID).
		Cols(
			"customer_name",
			"country",
			"address",
			"owner_id",
			"status",
			"remark",
			"customer_type",
			"cooperation_status",
			"market",
			"scale",
			"customer_group",
			"customer_grade",
			"customer_source",
			"customer_nature",
			"industry",
			"website",
		).
		Update(customer)
	if err != nil {
		return fmt.Errorf("UpdateCustomer: %w", err)
	}
	if affected == 0 {
		// MySQL can report zero changed rows for an unchanged form submission.
		_, err = GetCustomerByID(ctx, customer.ID)
		return err
	}
	return nil
}

func UpdateCustomerStatus(ctx context.Context, id int64, status string) error {
	if id <= 0 || (status != "enabled" && status != "disabled") {
		return fmt.Errorf("客户状态参数不正确")
	}
	affected, err := db.GetEngine(ctx).
		ID(id).
		Cols("status").
		Update(&Customer{Status: status})
	if err != nil {
		return fmt.Errorf("UpdateCustomerStatus: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("客户不存在")
	}
	return nil
}

func DeleteCustomer(ctx context.Context, id int64) error {
	if id <= 0 {
		return fmt.Errorf("客户ID不正确")
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		if _, err := GetCustomerByIDForUpdate(ctx, id); err != nil {
			return err
		}
		used, err := mail_model.CustomerHasMatchedMail(ctx, id)
		if err != nil {
			return err
		}
		if used {
			return fmt.Errorf("该客户的联系人已匹配邮件，不能删除客户")
		}
		affected, err := db.GetEngine(ctx).ID(id).Delete(new(Customer))
		if err != nil {
			return fmt.Errorf("DeleteCustomer: %w", err)
		}
		if affected == 0 {
			return fmt.Errorf("客户不存在")
		}
		if _, err = db.GetEngine(ctx).Where("customer_id = ?", id).Delete(new(CustomerTeamMember)); err != nil {
			return err
		}
		_, err = db.GetEngine(ctx).Where("customer_id = ?", id).Delete(new(CustomerContact))
		return err
	})
}

func CountProjectsByCustomer(ctx context.Context, customerID int64, customerName string) (int64, error) {
	if customerID <= 0 && strings.TrimSpace(customerName) == "" {
		return 0, nil
	}
	sess := db.GetEngine(ctx).Table("odm_project")
	if customerID > 0 && strings.TrimSpace(customerName) != "" {
		sess = sess.Where("customer_id = ? OR (customer_id = 0 AND customer_name = ?)", customerID, customerName)
	} else if customerID > 0 {
		sess = sess.Where("customer_id = ?", customerID)
	} else {
		sess = sess.Where("customer_name = ?", customerName)
	}
	return sess.Count(new(Project))
}

func ListProjectsByCustomer(ctx context.Context, customerID int64, customerName string) ([]*Project, error) {
	projects := make([]*Project, 0)
	if customerID <= 0 && strings.TrimSpace(customerName) == "" {
		return projects, nil
	}
	sess := db.GetEngine(ctx).Table("odm_project")
	if customerID > 0 && strings.TrimSpace(customerName) != "" {
		sess = sess.Where("customer_id = ? OR (customer_id = 0 AND customer_name = ?)", customerID, customerName)
	} else if customerID > 0 {
		sess = sess.Where("customer_id = ?", customerID)
	} else {
		sess = sess.Where("customer_name = ?", customerName)
	}
	err := sess.Desc("updated_at").Desc("id").Find(&projects)
	if err != nil {
		return nil, fmt.Errorf("ListProjectsByCustomer: %w", err)
	}
	return projects, nil
}
