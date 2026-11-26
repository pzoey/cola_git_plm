// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"

	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
)

// CustomerBrandRelationInput is the editable part of a customer brand relation.
type CustomerBrandRelationInput struct {
	CustomerID   int64
	BrandID      int64
	RelationType string
	Region       string
	Remark       string
	Status       string
}

func (input *CustomerBrandRelationInput) normalize() {
	input.RelationType = strings.TrimSpace(input.RelationType)
	input.Region = strings.TrimSpace(input.Region)
	input.Remark = strings.TrimSpace(input.Remark)
	input.Status = strings.TrimSpace(input.Status)
	if input.Status == "" {
		input.Status = odm_model.CustomerBrandStatusEnabled
	}
}

func (input CustomerBrandRelationInput) Validate() error {
	if input.CustomerID <= 0 {
		return fmt.Errorf("请选择客户")
	}
	if input.BrandID <= 0 {
		return fmt.Errorf("请选择品牌")
	}
	if !odm_model.IsValidCustomerBrandRelationType(input.RelationType) {
		return fmt.Errorf("合作关系类型不正确")
	}
	if !odm_model.IsValidCustomerBrandStatus(input.Status) {
		return fmt.Errorf("合作关系状态不正确")
	}
	if len(input.Region) > 100 {
		return fmt.Errorf("经营区域不能超过 100 个字符")
	}
	if len(input.Remark) > 500 {
		return fmt.Errorf("备注不能超过 500 个字符")
	}
	return nil
}

// ListCustomerBrandRelations returns the relations of a customer the caller may
// read, with the brand joined for display.
func ListCustomerBrandRelations(ctx context.Context, doer *user_model.User, customerID int64) ([]*odm_model.CustomerBrandView, error) {
	if _, err := GetCustomerForUser(ctx, doer, customerID); err != nil {
		return nil, err
	}
	return odm_model.ListCustomerBrandViews(ctx, customerID)
}

// ListBrandCustomerRelations returns the customers of a brand the caller may
// read, each joined with the customer row.
func ListBrandCustomerRelations(ctx context.Context, doer *user_model.User, brandID int64) ([]*odm_model.BrandCustomerView, error) {
	if _, err := GetBrandForUser(ctx, doer, brandID); err != nil {
		return nil, err
	}
	return odm_model.ListBrandCustomerViews(ctx, brandID)
}

// CreateCustomerBrandRelation adds a business relation. The actor must be able
// to read both objects; the relation is rejected while the customer waits for
// its create approval or when the brand is disabled.
func CreateCustomerBrandRelation(ctx context.Context, actor *user_model.User, input CustomerBrandRelationInput) (*odm_model.CustomerBrand, error) {
	input.normalize()
	if err := input.Validate(); err != nil {
		return nil, err
	}
	if _, err := GetCustomerForUser(ctx, actor, input.CustomerID); err != nil {
		return nil, err
	}
	brand, err := GetBrandForUser(ctx, actor, input.BrandID)
	if err != nil {
		return nil, err
	}
	if err := EnsureBusinessWritable(ctx, "customer", input.CustomerID); err != nil {
		return nil, err
	}
	if brand.Status != odm_model.BrandStatusEnabled {
		return nil, fmt.Errorf("品牌已停用，不能新增合作关系")
	}

	exists, err := odm_model.CustomerBrandRelationExists(ctx, input.CustomerID, input.BrandID, input.RelationType, 0)
	if err != nil {
		return nil, err
	}
	if exists {
		return nil, fmt.Errorf("该客户与品牌已存在相同类型的合作关系")
	}

	relation := &odm_model.CustomerBrand{
		CustomerID:   input.CustomerID,
		BrandID:      input.BrandID,
		RelationType: input.RelationType,
		Region:       input.Region,
		Remark:       input.Remark,
		Status:       input.Status,
		CreatedBy:    operatorID(actor),
	}
	if err := odm_model.CreateCustomerBrandRelation(ctx, relation); err != nil {
		return nil, err
	}
	// Keep the compatibility owner column consistent when the brand had no
	// owner yet; it is never used as the unique ownership constraint.
	if input.RelationType == odm_model.CustomerBrandRelationOwner && brand.CustomerID == 0 {
		if err := odm_model.SetBrandOwnerCustomer(ctx, brand.ID, input.CustomerID); err != nil {
			return nil, err
		}
	}
	return relation, nil
}

// UpdateCustomerBrandRelation edits type, region, remark and status.
func UpdateCustomerBrandRelation(ctx context.Context, actor *user_model.User, id int64, input CustomerBrandRelationInput) error {
	input.normalize()
	if err := input.Validate(); err != nil {
		return err
	}
	relation, err := odm_model.GetCustomerBrandRelation(ctx, id)
	if err != nil {
		return err
	}
	if input.CustomerID != relation.CustomerID || input.BrandID != relation.BrandID {
		return fmt.Errorf("合作关系所属客户与品牌不可修改")
	}
	if _, err := GetCustomerForUser(ctx, actor, relation.CustomerID); err != nil {
		return err
	}
	if _, err := GetBrandForUser(ctx, actor, relation.BrandID); err != nil {
		return err
	}
	if err := EnsureBusinessWritable(ctx, "customer", relation.CustomerID); err != nil {
		return err
	}

	exists, err := odm_model.CustomerBrandRelationExists(ctx, relation.CustomerID, relation.BrandID, input.RelationType, id)
	if err != nil {
		return err
	}
	if exists {
		return fmt.Errorf("该客户与品牌已存在相同类型的合作关系")
	}

	return odm_model.UpdateCustomerBrandRelation(ctx, &odm_model.CustomerBrand{
		ID:           id,
		RelationType: input.RelationType,
		Region:       input.Region,
		Remark:       input.Remark,
		Status:       input.Status,
	})
}

// SetCustomerBrandRelationStatus enables or disables one relation. Disabling is
// the normal way to end a cooperation: history stays readable.
func SetCustomerBrandRelationStatus(ctx context.Context, actor *user_model.User, id int64, status string) error {
	relation, err := odm_model.GetCustomerBrandRelation(ctx, id)
	if err != nil {
		return err
	}
	if _, err := GetCustomerForUser(ctx, actor, relation.CustomerID); err != nil {
		return err
	}
	if err := EnsureBusinessWritable(ctx, "customer", relation.CustomerID); err != nil {
		return err
	}
	return odm_model.UpdateCustomerBrandRelationStatus(ctx, id, status)
}

// RemoveCustomerBrandRelation deletes a relation. Opportunities already linked
// to the brand keep working because the brand record itself is untouched.
func RemoveCustomerBrandRelation(ctx context.Context, actor *user_model.User, id int64) error {
	relation, err := odm_model.GetCustomerBrandRelation(ctx, id)
	if err != nil {
		return err
	}
	if _, err := GetCustomerForUser(ctx, actor, relation.CustomerID); err != nil {
		return err
	}
	if err := EnsureBusinessWritable(ctx, "customer", relation.CustomerID); err != nil {
		return err
	}
	return odm_model.DeleteCustomerBrandRelation(ctx, id)
}

// CountBrandRelationsByCustomer exposes the relation count for the customer
// detail card without leaking the model layer into the router.
func CountCustomerBrandRelations(ctx context.Context, customerID int64) (int64, error) {
	return odm_model.CountBrandRelationsByCustomer(ctx, customerID)
}

// BrandRelationCustomerNames resolves the customer names of a brand's relations.
func BrandRelationCustomerNames(ctx context.Context, relations []*odm_model.CustomerBrandView) (map[int64]string, error) {
	raw := make([]*odm_model.CustomerBrand, 0, len(relations))
	for _, view := range relations {
		raw = append(raw, view.Relation)
	}
	return odm_model.BrandRelationCustomerNames(ctx, raw)
}

func operatorID(actor *user_model.User) int64 {
	if actor == nil {
		return 0
	}
	return actor.ID
}
