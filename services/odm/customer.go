// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// CustomerInput carries every editable customer field. Money values are in the
// smallest currency unit (分) and dictionary values are odm_dict_item item keys.
type CustomerInput struct {
	CustomerCode      string
	CustomerName      string
	CustomerShortName string
	Country           string
	Province          string
	City              string
	Address           string
	Website           string
	ContactName       string
	ContactPhone      string
	ContactEmail      string

	CustomerType      string
	CooperationStatus string
	Market            string
	Scale             string
	CustomerNature    string
	Industry        string
	CustomerLevel   string
	EnterpriseScale string
	Source          string
	SalesRegion     string

	AnnualRevenueFen        int64
	EmployeeCount           int64
	AnnualPurchaseAmountFen int64
	AnnualPurchaseQuantity  int64
	CooperationYears        int64

	MajorSuppliers          string
	MajorPurchaseCategories string

	OwnerID  int64
	ParentID int64

	Status string
	Remark string
	// SubmitToken is the rendered form token; it makes a double submit a single
	// approval instance and is never trusted as an approval decision.
	SubmitToken string
}

func ListCustomers(ctx context.Context, opts odm_model.CustomerListOptions) ([]*odm_model.Customer, int64, error) {
	return odm_model.ListCustomers(ctx, opts)
}

// ListCustomersForUser lists customers inside the caller's data scope.
func ListCustomersForUser(ctx context.Context, doer *user_model.User, opts odm_model.CustomerListOptions) ([]*odm_model.Customer, int64, error) {
	scope, err := DataScopeCond(ctx, doer, "customer")
	if err != nil {
		return nil, 0, err
	}
	opts.Scope = scope
	return odm_model.ListCustomers(ctx, opts)
}

func GetCustomer(ctx context.Context, id int64) (*odm_model.Customer, error) {
	return odm_model.GetCustomerByID(ctx, id)
}

// GetCustomerForUser loads a customer and enforces the caller's data scope.
// Every page and API entry must use this variant.
func GetCustomerForUser(ctx context.Context, doer *user_model.User, id int64) (*odm_model.Customer, error) {
	customer, err := odm_model.GetCustomerByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := EnsureBusinessReadable(ctx, doer, "customer", id); err != nil {
		return nil, err
	}
	return customer, nil
}

func CreateCustomer(ctx context.Context, actor *user_model.User, input CustomerInput) (*ApprovalCreateResult, error) {
	input.normalize()
	if err := input.Validate(true); err != nil {
		return nil, err
	}
	if err := validateCustomerOwner(ctx, input.OwnerID); err != nil {
		return nil, err
	}
	if input.ParentID > 0 {
		if _, err := odm_model.GetCustomerByID(ctx, input.ParentID); err != nil {
			return nil, fmt.Errorf("上级客户不存在")
		}
	}

	exists, err := customerCodeExists(ctx, input.CustomerCode, 0)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, fmt.Errorf("客户编码已经存在")
	}

	return CreateBusinessWithApproval(ctx, ApprovalCreateRequest{
		BusinessType: "customer",
		Title:        input.CustomerName,
		Initiator:    actor,
		SubmitToken:  input.SubmitToken,
		Store: func(ctx context.Context, pending bool) (int64, string, error) {
			customer := input.toModel(0)
			customer.IsApproved = !pending
			if err := odm_model.CreateCustomer(ctx, customer); err != nil {
				return 0, "", err
			}
			return customer.ID, customer.CustomerName, nil
		},
	})
}

func UpdateCustomer(ctx context.Context, actor *user_model.User, id int64, input CustomerInput) error {
	if err := EnsureBusinessWritable(ctx, "customer", id); err != nil {
		return err
	}
	customer, err := odm_model.GetCustomerByID(ctx, id)
	if err != nil {
		return err
	}
	if err := EnsureBusinessReadable(ctx, actor, "customer", id); err != nil {
		return err
	}

	input.normalize()
	if err := input.Validate(false); err != nil {
		return err
	}
	if err := validateCustomerOwner(ctx, input.OwnerID); err != nil {
		return err
	}
	if err := validateCustomerParent(ctx, id, input.ParentID); err != nil {
		return err
	}

	before := *customer
	updated := input.toModel(customer.ID)
	traceID := NewApprovalTraceID()
	return db.WithTx(ctx, func(ctx context.Context) error {
		if err := odm_model.UpdateCustomer(ctx, updated); err != nil {
			return err
		}
		after, err := odm_model.GetCustomerByID(ctx, id)
		if err != nil {
			return err
		}
		return RecordBusinessChange(ctx, BusinessChangeRequest{
			BusinessType: "customer",
			BusinessID:   id,
			Operation:    odm_model.BusinessChangeUpdate,
			Operator:     actor,
			TraceID:      traceID,
			Before:       before,
			After:        after,
		})
	})
}

// SetCustomerParent only changes the hierarchy link, guarded against cycles.
func SetCustomerParent(ctx context.Context, actor *user_model.User, id, parentID int64) error {
	if err := EnsureBusinessWritable(ctx, "customer", id); err != nil {
		return err
	}
	if _, err := GetCustomerForUser(ctx, actor, id); err != nil {
		return err
	}
	if err := validateCustomerParent(ctx, id, parentID); err != nil {
		return err
	}
	return odm_model.SetCustomerParent(ctx, id, parentID)
}

func SetCustomerStatus(ctx context.Context, id int64, status string) error {
	if status != "enabled" && status != "disabled" {
		return fmt.Errorf("客户状态不正确")
	}
	if err := EnsureBusinessWritable(ctx, "customer", id); err != nil {
		return err
	}
	return odm_model.UpdateCustomerStatus(ctx, id, status)
}

func RemoveCustomer(ctx context.Context, actor *user_model.User, id int64) error {
	if err := EnsureBusinessWritable(ctx, "customer", id); err != nil {
		return err
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		customer, err := odm_model.GetCustomerByID(ctx, id)
		if err != nil {
			return err
		}
		if err := EnsureBusinessReadable(ctx, actor, "customer", id); err != nil {
			return err
		}

		count, err := odm_model.CountProjectsByCustomer(ctx, customer.ID, customer.CustomerName)
		if err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("该客户已经关联机会点，不能删除，请停用客户")
		}
		count, err = db.GetEngine(ctx).Where("customer_id = ?", id).Count(new(odm_model.ProjectRequirement))
		if err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("该客户已经关联需求，不能删除，请停用客户")
		}
		count, err = odm_model.CountLeadsByCustomer(ctx, id)
		if err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("该客户已经关联线索，不能删除，请停用客户")
		}
		count, err = odm_model.CountBrandsByCustomer(ctx, id)
		if err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("该客户下已有品牌资料，不能删除，请停用客户")
		}
		count, err = odm_model.CountBrandRelationsByCustomer(ctx, id)
		if err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("该客户已关联品牌合作关系，不能删除，请停用客户")
		}
		count, err = db.GetEngine(ctx).Where("parent_id = ?", id).Count(new(odm_model.Customer))
		if err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("该客户存在下级客户，不能删除，请先调整下级客户")
		}
		if err := odm_model.DeleteCustomer(ctx, id); err != nil {
			return err
		}
		return RecordBusinessChange(ctx, BusinessChangeRequest{
			BusinessType: "customer",
			BusinessID:   id,
			Operation:    odm_model.BusinessChangeDelete,
			Operator:     actor,
			TraceID:      NewApprovalTraceID(),
			Before:       customer,
		})
	})
}

func ListCustomerProjects(ctx context.Context, customer *odm_model.Customer) ([]*odm_model.Project, error) {
	if customer == nil {
		return []*odm_model.Project{}, nil
	}
	return odm_model.ListProjectsByCustomer(ctx, customer.ID, customer.CustomerName)
}

func customerCodeExists(ctx context.Context, code string, excludeID int64) (bool, error) {
	query := db.GetEngine(ctx).Where("customer_code = ?", code)
	if excludeID > 0 {
		query = query.And("id != ?", excludeID)
	}
	return query.Exist(new(odm_model.Customer))
}

// validateCustomerParent rejects a self reference and a direct cycle.
func validateCustomerParent(ctx context.Context, id, parentID int64) error {
	if parentID <= 0 {
		return nil
	}
	if parentID == id {
		return fmt.Errorf("上级客户不能是客户自身")
	}
	parent, err := odm_model.GetCustomerByID(ctx, parentID)
	if err != nil {
		return fmt.Errorf("上级客户不存在")
	}
	if parent.ParentID == id {
		return fmt.Errorf("上级客户与当前客户互为上级，请调整后再保存")
	}
	return nil
}

func (input *CustomerInput) normalize() {
	input.CustomerCode = strings.TrimSpace(input.CustomerCode)
	input.CustomerName = strings.TrimSpace(input.CustomerName)
	input.CustomerShortName = strings.TrimSpace(input.CustomerShortName)
	input.Country = strings.TrimSpace(input.Country)
	input.Province = strings.TrimSpace(input.Province)
	input.City = strings.TrimSpace(input.City)
	input.Address = strings.TrimSpace(input.Address)
	input.Website = strings.TrimSpace(input.Website)
	input.ContactName = strings.TrimSpace(input.ContactName)
	input.ContactPhone = strings.TrimSpace(input.ContactPhone)
	input.ContactEmail = strings.TrimSpace(input.ContactEmail)
	input.CustomerType = strings.TrimSpace(input.CustomerType)
	input.CooperationStatus = strings.TrimSpace(input.CooperationStatus)
	input.Market = strings.TrimSpace(input.Market)
	input.Scale = strings.TrimSpace(input.Scale)
	input.CustomerNature = strings.TrimSpace(input.CustomerNature)
	input.Industry = strings.TrimSpace(input.Industry)
	input.CustomerLevel = strings.TrimSpace(input.CustomerLevel)
	input.EnterpriseScale = strings.TrimSpace(input.EnterpriseScale)
	input.Source = strings.TrimSpace(input.Source)
	input.SalesRegion = strings.TrimSpace(input.SalesRegion)
	input.MajorSuppliers = strings.TrimSpace(input.MajorSuppliers)
	input.MajorPurchaseCategories = odm_model.NormalizeMultiValue(input.MajorPurchaseCategories)
	input.Status = strings.TrimSpace(input.Status)
	input.Remark = strings.TrimSpace(input.Remark)
	if input.Status == "" {
		input.Status = "enabled"
	}
}

func (input CustomerInput) Validate(requireCode bool) error {
	if requireCode && input.CustomerCode == "" {
		return fmt.Errorf("客户编码不能为空")
	}
	if input.CustomerName == "" {
		return fmt.Errorf("客户名称不能为空")
	}
	if input.OwnerID < 0 {
		return fmt.Errorf("客户负责人不正确")
	}
	if input.ParentID < 0 {
		return fmt.Errorf("上级客户不正确")
	}
	if input.Status != "enabled" && input.Status != "disabled" {
		return fmt.Errorf("客户状态不正确")
	}
	for _, amount := range []struct {
		label string
		value int64
	}{
		{"年营业额", input.AnnualRevenueFen},
		{"年采购金额", input.AnnualPurchaseAmountFen},
		{"员工人数", input.EmployeeCount},
		{"年采购数量", input.AnnualPurchaseQuantity},
		{"合作年限", input.CooperationYears},
	} {
		if amount.value < 0 {
			return fmt.Errorf("%s不能为负数", amount.label)
		}
	}
	return nil
}

func (input CustomerInput) toModel(id int64) *odm_model.Customer {
	return &odm_model.Customer{
		ID:                      id,
		CustomerCode:            input.CustomerCode,
		CustomerName:            input.CustomerName,
		CustomerShortName:       input.CustomerShortName,
		Country:                 input.Country,
		Province:                input.Province,
		City:                    input.City,
		Address:                 input.Address,
		Website:                 input.Website,
		ContactName:             input.ContactName,
		ContactPhone:            input.ContactPhone,
		ContactEmail:            input.ContactEmail,
		CustomerType:            input.CustomerType,
		CooperationStatus:       input.CooperationStatus,
		Market:                  input.Market,
		Scale:                   input.Scale,
		CustomerNature:          input.CustomerNature,
		Industry:                input.Industry,
		CustomerLevel:           input.CustomerLevel,
		EnterpriseScale:         input.EnterpriseScale,
		Source:                  input.Source,
		SalesRegion:             input.SalesRegion,
		AnnualRevenueFen:        input.AnnualRevenueFen,
		EmployeeCount:           input.EmployeeCount,
		AnnualPurchaseAmountFen: input.AnnualPurchaseAmountFen,
		AnnualPurchaseQuantity:  input.AnnualPurchaseQuantity,
		CooperationYears:        input.CooperationYears,
		MajorSuppliers:          input.MajorSuppliers,
		MajorPurchaseCategories: input.MajorPurchaseCategories,
		OwnerID:                 input.OwnerID,
		ParentID:                input.ParentID,
		Status:                  input.Status,
		Remark:                  input.Remark,
	}
}
