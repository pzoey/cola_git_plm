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

type SupplierInput struct {
	SupplierCode string
	SupplierName string
	Status       string
	Remark       string
	SubmitToken  string
}

func ListSuppliers(
	ctx context.Context,
	opts odm_model.SupplierListOptions,
) ([]*odm_model.Supplier, int64, error) {
	return odm_model.ListSuppliers(ctx, opts)
}

// ListSuppliersForUser lists suppliers inside the caller's data scope.
func ListSuppliersForUser(ctx context.Context, doer *user_model.User, opts odm_model.SupplierListOptions) ([]*odm_model.Supplier, int64, error) {
	scope, err := DataScopeCond(ctx, doer, "supplier")
	if err != nil {
		return nil, 0, err
	}
	opts.Scope = scope
	return odm_model.ListSuppliers(ctx, opts)
}

func GetSupplier(ctx context.Context, id int64) (*odm_model.Supplier, error) {
	return odm_model.GetSupplierByID(ctx, id)
}

// GetSupplierForUser loads a supplier and enforces the caller's data scope.
func GetSupplierForUser(ctx context.Context, doer *user_model.User, id int64) (*odm_model.Supplier, error) {
	supplier, err := odm_model.GetSupplierByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := EnsureBusinessReadable(ctx, doer, "supplier", id); err != nil {
		return nil, err
	}
	return supplier, nil
}

func CreateSupplier(ctx context.Context, actor *user_model.User, input SupplierInput) (*ApprovalCreateResult, error) {
	input.normalize()

	if err := input.Validate(true); err != nil {
		return nil, err
	}

	exists, err := supplierCodeExists(ctx, input.SupplierCode, 0)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, fmt.Errorf("供应商编码已经存在")
	}

	return CreateBusinessWithApproval(ctx, ApprovalCreateRequest{
		BusinessType: "supplier",
		Title:        input.SupplierName,
		Initiator:    actor,
		SubmitToken:  input.SubmitToken,
		Store: func(ctx context.Context, pending bool) (int64, string, error) {
			supplier := &odm_model.Supplier{
				SupplierCode: input.SupplierCode,
				SupplierName: input.SupplierName,
				Status:       input.Status,
				Remark:       input.Remark,
				IsApproved:   !pending,
			}
			if err := odm_model.CreateSupplier(ctx, supplier); err != nil {
				return 0, "", err
			}
			return supplier.ID, supplier.SupplierName, nil
		},
	})
}

func UpdateSupplier(ctx context.Context, actor *user_model.User, id int64, input SupplierInput) error {
	if err := EnsureBusinessWritable(ctx, "supplier", id); err != nil {
		return err
	}
	supplier, err := odm_model.GetSupplierByID(ctx, id)
	if err != nil {
		return err
	}
	if err := EnsureBusinessReadable(ctx, actor, "supplier", id); err != nil {
		return err
	}

	input.normalize()
	if err := input.Validate(false); err != nil {
		return err
	}

	before := *supplier
	supplier.SupplierName = input.SupplierName
	supplier.Status = input.Status
	supplier.Remark = input.Remark
	traceID := NewApprovalTraceID()
	return db.WithTx(ctx, func(ctx context.Context) error {
		if err := odm_model.UpdateSupplier(ctx, supplier); err != nil {
			return err
		}
		after, err := odm_model.GetSupplierByID(ctx, id)
		if err != nil {
			return err
		}
		return RecordBusinessChange(ctx, BusinessChangeRequest{
			BusinessType: "supplier",
			BusinessID:   id,
			Operation:    odm_model.BusinessChangeUpdate,
			Operator:     actor,
			TraceID:      traceID,
			Before:       before,
			After:        after,
		})
	})
}

func SetSupplierStatus(ctx context.Context, id int64, status string) error {
	if status != "enabled" && status != "disabled" {
		return fmt.Errorf("供应商状态不正确")
	}
	if err := EnsureBusinessWritable(ctx, "supplier", id); err != nil {
		return err
	}
	return odm_model.UpdateSupplierStatus(ctx, id, status)
}

func RemoveSupplier(ctx context.Context, actor *user_model.User, id int64) error {
	if err := EnsureBusinessWritable(ctx, "supplier", id); err != nil {
		return err
	}
	before, err := odm_model.GetSupplierByID(ctx, id)
	if err != nil {
		return err
	}
	if err := EnsureBusinessReadable(ctx, actor, "supplier", id); err != nil {
		return err
	}

	hasMaterialTable, err := db.GetEngine(ctx).IsTableExist("odm_material")
	if err != nil {
		return fmt.Errorf("RemoveSupplier: check material table: %w", err)
	}

	if hasMaterialTable {
		count, err := db.GetEngine(ctx).
			Table("odm_material").
			Where("supplier_id = ?", id).
			Count()
		if err != nil {
			return fmt.Errorf("RemoveSupplier: count materials: %w", err)
		}
		if count > 0 {
			return fmt.Errorf("该供应商已经关联物料，不能删除，请停用供应商")
		}
	}

	hasInquiryTable, err := db.GetEngine(ctx).IsTableExist("odm_material_inquiry_supplier")
	if err != nil {
		return err
	}
	if hasInquiryTable {
		used, err := db.GetEngine(ctx).Where("supplier_id = ?", id).Exist(new(odm_model.MaterialInquirySupplier))
		if err != nil {
			return err
		}
		if used {
			return fmt.Errorf("该供应商已有询价或历史报价，不能删除，请停用供应商")
		}
	}
	return db.WithTx(ctx, func(ctx context.Context) error {
		if err := odm_model.DeleteSupplier(ctx, id); err != nil {
			return err
		}
		return RecordBusinessChange(ctx, BusinessChangeRequest{
			BusinessType: "supplier",
			BusinessID:   id,
			Operation:    odm_model.BusinessChangeDelete,
			Operator:     actor,
			TraceID:      NewApprovalTraceID(),
			Before:       before,
		})
	})
}

func supplierCodeExists(ctx context.Context, code string, excludeID int64) (bool, error) {
	query := db.GetEngine(ctx).Where("supplier_code = ?", code)

	if excludeID > 0 {
		query = query.And("id != ?", excludeID)
	}

	return query.Exist(new(odm_model.Supplier))
}

func (input *SupplierInput) normalize() {
	input.SupplierCode = strings.TrimSpace(input.SupplierCode)
	input.SupplierName = strings.TrimSpace(input.SupplierName)
	input.Status = strings.TrimSpace(input.Status)
	input.Remark = strings.TrimSpace(input.Remark)

	if input.Status == "" {
		input.Status = "enabled"
	}
}

func (input SupplierInput) Validate(requireCode bool) error {
	if requireCode && input.SupplierCode == "" {
		return fmt.Errorf("供应商编码不能为空")
	}
	if input.SupplierName == "" {
		return fmt.Errorf("供应商名称不能为空")
	}
	if input.Status != "enabled" && input.Status != "disabled" {
		return fmt.Errorf("供应商状态不正确")
	}
	return nil
}
