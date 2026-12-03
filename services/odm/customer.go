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

type CustomerInput struct {
	CustomerCode      string
	CustomerName      string
	Country           string
	Address           string
	OwnerID           int64
	Status            string
	Remark            string
	CustomerType      string
	CooperationStatus string
	Market            string
	Scale             string
	CustomerGroup     string
	CustomerGrade     string
	CustomerSource    string
	CustomerNature    string
	Industry          string
	Website           string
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
	customers, total, err := odm_model.ListCustomers(ctx, opts)
	if err != nil {
		return nil, 0, err
	}
	// List, export and API output show the primary contact of each customer.
	if err := odm_model.LoadPrimaryContacts(ctx, customers); err != nil {
		return nil, 0, err
	}
	if err := LoadCustomerDictionaryLabels(ctx, customers...); err != nil {
		return nil, 0, err
	}
	return customers, total, nil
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
	if err := LoadCustomerDictionaryLabels(ctx, customer); err != nil {
		return nil, err
	}
	return customer, nil
}

// prepareCustomerCreate normalizes and checks a new customer shared by the
// manual create and the import entry.
func prepareCustomerCreate(ctx context.Context, input *CustomerInput) error {
	input.normalize()
	if err := input.Validate(true); err != nil {
		return err
	}
	if err := input.validateDictionaries(ctx, nil); err != nil {
		return err
	}
	if err := validateCustomerOwner(ctx, input.OwnerID); err != nil {
		return err
	}
	exists, err := customerCodeExists(ctx, input.CustomerCode, 0)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("客户编码已经存在")
	}
	return nil
}

func CreateCustomer(ctx context.Context, actor *user_model.User, input CustomerInput) (*ApprovalCreateResult, error) {
	if err := prepareCustomerCreate(ctx, &input); err != nil {
		return nil, err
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

// ImportCustomer is the customer import entry. Imported customers take effect
// directly and skip the create approval; manual creation (CreateCustomer) still
// follows the approval flow.
func ImportCustomer(ctx context.Context, actor *user_model.User, input CustomerInput) (*ApprovalCreateResult, error) {
	if err := requireApprovalActor(actor); err != nil {
		return nil, err
	}
	if err := prepareCustomerCreate(ctx, &input); err != nil {
		return nil, err
	}
	traceID := NewApprovalTraceID()
	var businessID int64
	err := db.WithTx(ctx, func(ctx context.Context) error {
		customer := input.toModel(0)
		customer.IsApproved = true
		if err := odm_model.CreateCustomer(ctx, customer); err != nil {
			return err
		}
		businessID = customer.ID
		return recordBusinessCreate(ctx, "customer", customer.ID, actor, traceID)
	})
	if err != nil {
		return nil, err
	}
	return &ApprovalCreateResult{BusinessID: businessID, IsApproved: true, TraceID: traceID}, nil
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

	// The owner is changed only through the owner change dialog
	// (ChangeCustomerOwner, odm:customer:owner-change); editing keeps it.
	input.OwnerID = customer.OwnerID
	input.normalize()
	if err := input.Validate(false); err != nil {
		return err
	}

	if err := input.validateDictionaries(ctx, customer); err != nil {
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
			return fmt.Errorf("该客户已经关联工作事项，不能删除，请停用客户")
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

func (input *CustomerInput) normalize() {
	input.CustomerCode = strings.TrimSpace(input.CustomerCode)
	input.CustomerName = strings.TrimSpace(input.CustomerName)
	input.Country = strings.TrimSpace(input.Country)
	input.Address = strings.TrimSpace(input.Address)
	input.Status = strings.TrimSpace(input.Status)
	input.Remark = strings.TrimSpace(input.Remark)
	input.CustomerType = strings.TrimSpace(input.CustomerType)
	input.CooperationStatus = strings.TrimSpace(input.CooperationStatus)
	input.Market = strings.TrimSpace(input.Market)
	input.Scale = strings.TrimSpace(input.Scale)
	input.CustomerGroup = strings.TrimSpace(input.CustomerGroup)
	input.CustomerGrade = strings.TrimSpace(input.CustomerGrade)
	input.CustomerSource = strings.TrimSpace(input.CustomerSource)
	input.CustomerNature = strings.TrimSpace(input.CustomerNature)
	input.Industry = strings.TrimSpace(input.Industry)
	input.Website = strings.TrimSpace(input.Website)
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
	if input.Website != "" && (len(input.Website) > 500 || !IsSchemaURL(input.Website)) {
		return fmt.Errorf("公司网址须为有效的 http:// 或 https:// 链接，最多 500 字节")
	}
	if input.OwnerID < 0 {
		return fmt.Errorf("客户负责人不正确")
	}
	if input.Status != "enabled" && input.Status != "disabled" {
		return fmt.Errorf("客户状态不正确")
	}
	return nil
}

func (input CustomerInput) toModel(id int64) *odm_model.Customer {
	return &odm_model.Customer{
		ID:                id,
		CustomerCode:      input.CustomerCode,
		CustomerName:      input.CustomerName,
		Country:           input.Country,
		Address:           input.Address,
		OwnerID:           input.OwnerID,
		Status:            input.Status,
		Remark:            input.Remark,
		CustomerType:      input.CustomerType,
		CooperationStatus: input.CooperationStatus,
		Market:            input.Market,
		Scale:             input.Scale,
		CustomerGroup:     input.CustomerGroup,
		CustomerGrade:     input.CustomerGrade,
		CustomerSource:    input.CustomerSource,
		CustomerNature:    input.CustomerNature,
		Industry:          input.Industry,
		Website:           input.Website,
	}
}
