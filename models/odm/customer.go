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

type Customer struct {
	ID int64 `xorm:"pk autoincr"`

	CustomerCode string `xorm:"VARCHAR(100) NOT NULL UNIQUE"`
	CustomerName string `xorm:"VARCHAR(255) NOT NULL"`
	Country      string `xorm:"VARCHAR(100)"`
	ContactName  string `xorm:"VARCHAR(100)"`
	ContactPhone string `xorm:"VARCHAR(50)"`
	ContactEmail string `xorm:"VARCHAR(255)"`
	Address      string `xorm:"VARCHAR(500)"`
	OwnerID      int64  `xorm:"NOT NULL DEFAULT 0 INDEX"`

	// CustomerShortName is the short display name used by lists.
	CustomerShortName string `xorm:"VARCHAR(100)"`
	// CustomerType / CustomerNature / Industry / CustomerLevel /
	// EnterpriseScale / Source / SalesRegion hold the item key of the matching
	// odm_dict_item dictionary type, so administrators maintain the options.
	CustomerType      string `xorm:"VARCHAR(100) INDEX"`
	CooperationStatus string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	Market            string `xorm:"VARCHAR(255) NOT NULL DEFAULT ''"`
	Scale             string `xorm:"VARCHAR(100) NOT NULL DEFAULT ''"`
	CustomerNature string `xorm:"VARCHAR(50)"`
	Industry       string `xorm:"VARCHAR(100) INDEX"`
	Website        string `xorm:"VARCHAR(255)"`
	Province       string `xorm:"VARCHAR(100)"`
	City           string `xorm:"VARCHAR(100)"`

	CustomerLevel   string `xorm:"VARCHAR(50) INDEX"`
	EnterpriseScale string `xorm:"VARCHAR(50)"`

	// Money is stored in the smallest currency unit (分), identical to
	// odm_project.target_amount_fen. Quantities are plain integers.
	AnnualRevenueFen        int64  `xorm:"NOT NULL DEFAULT 0"`
	EmployeeCount           int64  `xorm:"NOT NULL DEFAULT 0"`
	AnnualPurchaseAmountFen int64  `xorm:"NOT NULL DEFAULT 0"`
	AnnualPurchaseQuantity  int64  `xorm:"NOT NULL DEFAULT 0"`
	CooperationYears        int64  `xorm:"NOT NULL DEFAULT 0"`
	MajorSuppliers          string `xorm:"VARCHAR(1000)"`
	// MajorPurchaseCategories is a dictionary key list serialized as
	// "|key1|key2|" so SQL can filter a single key with LIKE '%|key|%'.
	MajorPurchaseCategories string `xorm:"VARCHAR(500)"`

	Source      string `xorm:"VARCHAR(50) INDEX"`
	SalesRegion string `xorm:"VARCHAR(100) INDEX"`

	// ParentID links a sub-customer to its parent customer, 0 means top level.
	ParentID int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`

	Status string `xorm:"VARCHAR(20) NOT NULL"`
	Remark string `xorm:"TEXT"`

	// IsApproved is owned by the approval service: a create starts unapproved
	// while an approval flow is enabled and becomes visible once approved.
	IsApproved bool `xorm:"NOT NULL DEFAULT true"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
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
	// Profile filters mirror the customer list filter panel and the import
	// duplicate check; they are exact matches on dictionary item keys.
	CustomerType  string
	CustomerLevel string
	Industry      string
	Source        string
	SalesRegion   string
	OwnerID       int64
	Page          int
	PageSize      int
	// Scope is the unified data permission condition of the caller. It is built
	// by services/odm.DataScopeCond and must be applied before counting.
	Scope builder.Cond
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
		condition := "(LOWER(customer_code) LIKE ? OR LOWER(customer_name) LIKE ? OR LOWER(country) LIKE ? OR LOWER(contact_name) LIKE ?)"
		countQuery = countQuery.Where(condition, like, like, like, like)
		listQuery = listQuery.Where(condition, like, like, like, like)
	}

	if opts.Status != "" {
		countQuery = countQuery.And("status = ?", opts.Status)
		listQuery = listQuery.And("status = ?", opts.Status)
	}

	for _, filter := range []struct{ column, value string }{
		{"customer_type", opts.CustomerType}, {"customer_level", opts.CustomerLevel},
		{"industry", opts.Industry}, {"source", opts.Source}, {"sales_region", opts.SalesRegion},
	} {
		if value := strings.TrimSpace(filter.value); value != "" {
			countQuery = countQuery.And(filter.column+" = ?", value)
			listQuery = listQuery.And(filter.column+" = ?", value)
		}
	}
	if opts.OwnerID > 0 {
		countQuery = countQuery.And("owner_id = ?", opts.OwnerID)
		listQuery = listQuery.And("owner_id = ?", opts.OwnerID)
	}

	for _, filter := range []struct {
		column, value string
		exact         bool
	}{
		{"customer_code", opts.Code, true}, {"customer_name", opts.Name, false},
		{"contact_name", opts.ContactName, false}, {"contact_email", opts.ContactEmail, true},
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
	if opts.Scope != nil {
		countQuery = countQuery.Where(opts.Scope)
		listQuery = listQuery.Where(opts.Scope)
	}
	total, err := countQuery.Count(new(Customer))
	if err != nil {
		return nil, 0, fmt.Errorf("ListCustomers: count: %w", err)
	}

	customers := make([]*Customer, 0)
	err = listQuery.
		Desc("updated_at").
		Desc("id").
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

// SetCustomerApprovalState is used by the import to keep imported customers
// unapproved: the import may never approve a business record, and the column has
// a database default of true, so the value has to be written explicitly after
// the insert.
func SetCustomerApprovalState(ctx context.Context, customerID int64, approved bool) error {
	if customerID <= 0 {
		return fmt.Errorf("客户 ID 不正确")
	}
	if _, err := db.GetEngine(ctx).
		Table("odm_customer").
		Where("id = ?", customerID).
		Update(map[string]any{"is_approved": approved}); err != nil {
		return fmt.Errorf("更新客户审批状态失败: %w", err)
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
			"customer_short_name",
			"customer_type",
			"cooperation_status",
			"market",
			"scale",
			"customer_nature",
			"industry",
			"website",
			"province",
			"city",
			"customer_level",
			"enterprise_scale",
			"annual_revenue_fen",
			"employee_count",
			"annual_purchase_amount_fen",
			"annual_purchase_quantity",
			"cooperation_years",
			"major_suppliers",
			"major_purchase_categories",
			"source",
			"sales_region",
			"parent_id",
			"country",
			"contact_name",
			"contact_phone",
			"contact_email",
			"address",
			"owner_id",
			"status",
			"remark",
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
		affected, err := db.GetEngine(ctx).ID(id).Delete(new(Customer))
		if err != nil {
			return fmt.Errorf("DeleteCustomer: %w", err)
		}
		if affected == 0 {
			return fmt.Errorf("客户不存在")
		}
		_, err = db.GetEngine(ctx).Where("customer_id = ?", id).Delete(new(CustomerTeamMember))
		if err != nil {
			return err
		}
		// Relations and sub-customer links must not survive the customer, but
		// the brands themselves are independent business records.
		if _, err = db.GetEngine(ctx).Where("customer_id = ?", id).Delete(new(CustomerBrand)); err != nil {
			return err
		}
		_, err = db.GetEngine(ctx).Where("parent_id = ?", id).Cols("parent_id").Update(&Customer{ParentID: 0})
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

// ListProjectsByBrand returns the opportunities that reference a brand.
func ListProjectsByBrand(ctx context.Context, brandID int64) ([]*Project, error) {
	projects := make([]*Project, 0)
	if brandID <= 0 {
		return projects, nil
	}
	if err := db.GetEngine(ctx).
		Table("odm_project").
		Where("brand_id = ?", brandID).
		Desc("updated_at").Desc("id").
		Find(&projects); err != nil {
		return nil, fmt.Errorf("ListProjectsByBrand: %w", err)
	}
	return projects, nil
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
