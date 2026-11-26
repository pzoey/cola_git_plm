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

const (
	CustomerBrandStatusEnabled  = "enabled"
	CustomerBrandStatusDisabled = "disabled"

	CustomerBrandRelationOwner       = "owner"
	CustomerBrandRelationOperator    = "operator"
	CustomerBrandRelationAgent       = "agent"
	CustomerBrandRelationDistributor = "distributor"
	CustomerBrandRelationPurchaser   = "purchaser"
	CustomerBrandRelationOther       = "other"
)

// CustomerBrandRelationTypes lists the fixed relation types in display order.
var CustomerBrandRelationTypes = []struct {
	Type  string
	Label string
}{
	{CustomerBrandRelationOwner, "品牌所有者"},
	{CustomerBrandRelationOperator, "品牌运营方"},
	{CustomerBrandRelationAgent, "品牌代理商"},
	{CustomerBrandRelationDistributor, "品牌经销商"},
	{CustomerBrandRelationPurchaser, "品牌采购方"},
	{CustomerBrandRelationOther, "其他合作关系"},
}

// BrandCustomerIDsByBrand maps brand IDs to the customer IDs that currently
// have an enabled relation with them, for customer-scoped brand pickers.
func BrandCustomerIDsByBrand(ctx context.Context) (map[int64][]int64, error) {
	relations := make([]*CustomerBrand, 0, 64)
	if err := db.GetEngine(ctx).Where("status = ?", CustomerBrandStatusEnabled).Find(&relations); err != nil {
		return nil, err
	}
	result := make(map[int64][]int64, len(relations))
	for _, relation := range relations {
		result[relation.BrandID] = append(result[relation.BrandID], relation.CustomerID)
	}
	return result, nil
}

// IsValidCustomerBrandRelationType reports whether the relation type is one of
// the fixed business types.
func IsValidCustomerBrandRelationType(relationType string) bool {
	for _, item := range CustomerBrandRelationTypes {
		if item.Type == relationType {
			return true
		}
	}
	return false
}

// CustomerBrandRelationTypeLabel resolves the Chinese label of a relation type.
func CustomerBrandRelationTypeLabel(relationType string) string {
	for _, item := range CustomerBrandRelationTypes {
		if item.Type == relationType {
			return item.Label
		}
	}
	return relationType
}

// IsValidCustomerBrandStatus reports whether the relation status is supported.
func IsValidCustomerBrandStatus(status string) bool {
	return status == CustomerBrandStatusEnabled || status == CustomerBrandStatusDisabled
}

// CustomerBrand is the many-to-many relation between a customer and a brand.
// Brand.CustomerID stays as the compatibility ownership field, while this table
// carries every active business relation (owner, operator, agent, ...).
type CustomerBrand struct {
	ID int64 `xorm:"pk autoincr"`

	CustomerID int64 `xorm:"NOT NULL DEFAULT 0 UNIQUE(customer_brand_relation) INDEX"`
	BrandID    int64 `xorm:"NOT NULL DEFAULT 0 UNIQUE(customer_brand_relation) INDEX"`

	RelationType string `xorm:"VARCHAR(20) NOT NULL UNIQUE(customer_brand_relation)"`

	Region string `xorm:"VARCHAR(100)"`
	Remark string `xorm:"VARCHAR(500)"`

	Status string `xorm:"VARCHAR(20) NOT NULL DEFAULT 'enabled' INDEX"`

	CreatedBy int64     `xorm:"NOT NULL DEFAULT 0"`
	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (CustomerBrand) TableName() string {
	return "odm_customer_brand"
}

func init() {
	db.RegisterModel(new(CustomerBrand))
}

// CustomerBrandView joins a relation with the brand it points at so list pages
// need one query per page instead of one lookup per row.
type CustomerBrandView struct {
	Relation *CustomerBrand
	Brand    *Brand
}

func ListCustomerBrandRelations(ctx context.Context, customerID int64) ([]*CustomerBrand, error) {
	relations := make([]*CustomerBrand, 0)
	if customerID <= 0 {
		return relations, nil
	}
	if err := db.GetEngine(ctx).
		Where("customer_id = ?", customerID).
		Asc("relation_type").Asc("id").
		Find(&relations); err != nil {
		return nil, fmt.Errorf("ListCustomerBrandRelations: %w", err)
	}
	return relations, nil
}

func ListBrandCustomerRelations(ctx context.Context, brandID int64) ([]*CustomerBrand, error) {
	relations := make([]*CustomerBrand, 0)
	if brandID <= 0 {
		return relations, nil
	}
	if err := db.GetEngine(ctx).
		Where("brand_id = ?", brandID).
		Asc("relation_type").Asc("id").
		Find(&relations); err != nil {
		return nil, fmt.Errorf("ListBrandCustomerRelations: %w", err)
	}
	return relations, nil
}

// ListCustomerBrandViews returns every relation of a customer with its brand.
func ListCustomerBrandViews(ctx context.Context, customerID int64) ([]*CustomerBrandView, error) {
	relations, err := ListCustomerBrandRelations(ctx, customerID)
	if err != nil {
		return nil, err
	}
	return buildCustomerBrandViews(ctx, relations)
}

// ListBrandCustomerViews returns every customer relation of a brand.
func ListBrandCustomerViews(ctx context.Context, brandID int64) ([]*BrandCustomerView, error) {
	relations, err := ListBrandCustomerRelations(ctx, brandID)
	if err != nil {
		return nil, err
	}
	views := make([]*BrandCustomerView, 0, len(relations))
	if len(relations) == 0 {
		return views, nil
	}
	customerIDs := make([]int64, 0, len(relations))
	seen := make(map[int64]struct{}, len(relations))
	for _, relation := range relations {
		if _, ok := seen[relation.CustomerID]; ok {
			continue
		}
		seen[relation.CustomerID] = struct{}{}
		customerIDs = append(customerIDs, relation.CustomerID)
	}
	customers := make([]*Customer, 0, len(customerIDs))
	if err := db.GetEngine(ctx).In("id", customerIDs).Find(&customers); err != nil {
		return nil, fmt.Errorf("读取客户失败: %w", err)
	}
	customerMap := make(map[int64]*Customer, len(customers))
	for _, customer := range customers {
		customerMap[customer.ID] = customer
	}
	for _, relation := range relations {
		views = append(views, &BrandCustomerView{Relation: relation, Customer: customerMap[relation.CustomerID]})
	}
	return views, nil
}

// BrandCustomerView joins a relation with the customer it points at, the brand
// detail page counterpart of CustomerBrandView.
type BrandCustomerView struct {
	Relation *CustomerBrand
	Customer *Customer
}

func buildCustomerBrandViews(ctx context.Context, relations []*CustomerBrand) ([]*CustomerBrandView, error) {
	views := make([]*CustomerBrandView, 0, len(relations))
	if len(relations) == 0 {
		return views, nil
	}
	brandIDs := make([]int64, 0, len(relations))
	seen := make(map[int64]struct{}, len(relations))
	for _, relation := range relations {
		if _, ok := seen[relation.BrandID]; ok {
			continue
		}
		seen[relation.BrandID] = struct{}{}
		brandIDs = append(brandIDs, relation.BrandID)
	}
	brands := make([]*Brand, 0, len(brandIDs))
	if err := db.GetEngine(ctx).In("id", brandIDs).Find(&brands); err != nil {
		return nil, fmt.Errorf("读取品牌失败: %w", err)
	}
	brandMap := make(map[int64]*Brand, len(brands))
	for _, brand := range brands {
		brandMap[brand.ID] = brand
	}
	for _, relation := range relations {
		views = append(views, &CustomerBrandView{Relation: relation, Brand: brandMap[relation.BrandID]})
	}
	return views, nil
}

func GetCustomerBrandRelation(ctx context.Context, id int64) (*CustomerBrand, error) {
	if id <= 0 {
		return nil, fmt.Errorf("客户品牌关系不正确")
	}
	relation := new(CustomerBrand)
	has, err := db.GetEngine(ctx).ID(id).Get(relation)
	if err != nil {
		return nil, fmt.Errorf("读取客户品牌关系失败: %w", err)
	}
	if !has {
		return nil, fmt.Errorf("客户品牌关系不存在")
	}
	return relation, nil
}

// CustomerBrandRelationExists enforces the uniqueness of
// (customer, brand, relation_type) before the insert so the message is readable.
func CustomerBrandRelationExists(ctx context.Context, customerID, brandID int64, relationType string, excludeID int64) (bool, error) {
	session := db.GetEngine(ctx).
		Where("customer_id = ?", customerID).
		And("brand_id = ?", brandID).
		And("relation_type = ?", relationType)
	if excludeID > 0 {
		session = session.And("id <> ?", excludeID)
	}
	count, err := session.Count(new(CustomerBrand))
	if err != nil {
		return false, fmt.Errorf("检查客户品牌关系失败: %w", err)
	}
	return count > 0, nil
}

func CreateCustomerBrandRelation(ctx context.Context, relation *CustomerBrand) error {
	if relation == nil {
		return fmt.Errorf("客户品牌关系不能为空")
	}
	if _, err := db.GetEngine(ctx).Insert(relation); err != nil {
		if IsDuplicatedKeyError(err) {
			return fmt.Errorf("该客户与品牌已存在相同类型的合作关系")
		}
		return fmt.Errorf("创建客户品牌关系失败: %w", err)
	}
	return nil
}

func UpdateCustomerBrandRelation(ctx context.Context, relation *CustomerBrand) error {
	if relation == nil || relation.ID <= 0 {
		return fmt.Errorf("客户品牌关系不正确")
	}
	affected, err := db.GetEngine(ctx).
		ID(relation.ID).
		Cols("relation_type", "region", "remark", "status").
		Update(relation)
	if err != nil {
		if IsDuplicatedKeyError(err) {
			return fmt.Errorf("该客户与品牌已存在相同类型的合作关系")
		}
		return fmt.Errorf("更新客户品牌关系失败: %w", err)
	}
	if affected == 0 {
		if _, err := GetCustomerBrandRelation(ctx, relation.ID); err != nil {
			return err
		}
	}
	return nil
}

func UpdateCustomerBrandRelationStatus(ctx context.Context, id int64, status string) error {
	if id <= 0 || !IsValidCustomerBrandStatus(status) {
		return fmt.Errorf("客户品牌关系状态不正确")
	}
	affected, err := db.GetEngine(ctx).ID(id).Cols("status").Update(&CustomerBrand{Status: status})
	if err != nil {
		return fmt.Errorf("更新客户品牌关系状态失败: %w", err)
	}
	if affected == 0 {
		if _, err := GetCustomerBrandRelation(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

func DeleteCustomerBrandRelation(ctx context.Context, id int64) error {
	affected, err := db.GetEngine(ctx).ID(id).Delete(new(CustomerBrand))
	if err != nil {
		return fmt.Errorf("删除客户品牌关系失败: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("客户品牌关系不存在")
	}
	return nil
}

// HasActiveCustomerBrandRelation reports whether a customer and a brand are
// connected by at least one enabled relation. Opportunity creation uses it
// instead of comparing Brand.CustomerID.
func HasActiveCustomerBrandRelation(ctx context.Context, customerID, brandID int64) (bool, error) {
	if customerID <= 0 || brandID <= 0 {
		return false, nil
	}
	count, err := db.GetEngine(ctx).
		Where("customer_id = ?", customerID).
		And("brand_id = ?", brandID).
		And("status = ?", CustomerBrandStatusEnabled).
		Count(new(CustomerBrand))
	if err != nil {
		return false, fmt.Errorf("检查客户品牌关系失败: %w", err)
	}
	return count > 0, nil
}

// ListActiveBrandCustomerIDs maps brand id to the customers that have an
// enabled relation, so the opportunity brand selector can filter client side.
func ListActiveBrandCustomerIDs(ctx context.Context) (map[int64][]int64, error) {
	relations := make([]*CustomerBrand, 0)
	if err := db.GetEngine(ctx).
		Where("status = ?", CustomerBrandStatusEnabled).
		Asc("id").
		Find(&relations); err != nil {
		return nil, fmt.Errorf("读取客户品牌关系失败: %w", err)
	}
	result := make(map[int64][]int64, len(relations))
	for _, relation := range relations {
		result[relation.BrandID] = append(result[relation.BrandID], relation.CustomerID)
	}
	return result, nil
}

// CustomerBrandRelationCounts returns the enabled relation count per brand.
func CustomerBrandRelationCounts(ctx context.Context, brandIDs []int64) (map[int64]int64, error) {
	counts := make(map[int64]int64, len(brandIDs))
	if len(brandIDs) == 0 {
		return counts, nil
	}
	relations := make([]*CustomerBrand, 0)
	if err := db.GetEngine(ctx).
		In("brand_id", brandIDs).
		And("status = ?", CustomerBrandStatusEnabled).
		Find(&relations); err != nil {
		return nil, fmt.Errorf("统计品牌关联客户失败: %w", err)
	}
	for _, relation := range relations {
		counts[relation.BrandID]++
	}
	return counts, nil
}

// CountBrandRelationsByCustomer counts enabled brand relations of a customer.
func CountBrandRelationsByCustomer(ctx context.Context, customerID int64) (int64, error) {
	if customerID <= 0 {
		return 0, nil
	}
	count, err := db.GetEngine(ctx).
		Where("customer_id = ?", customerID).
		And("status = ?", CustomerBrandStatusEnabled).
		Count(new(CustomerBrand))
	if err != nil {
		return 0, fmt.Errorf("统计客户关联品牌失败: %w", err)
	}
	return count, nil
}

// ensureOwnerRelation guarantees that the compatibility owner customer keeps an
// owner relation after a brand is created or its owner customer changes.
func ensureOwnerRelation(ctx context.Context, customerID, brandID, actorID int64) error {
	if customerID <= 0 || brandID <= 0 {
		return nil
	}
	exists, err := CustomerBrandRelationExists(ctx, customerID, brandID, CustomerBrandRelationOwner, 0)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	return CreateCustomerBrandRelation(ctx, &CustomerBrand{
		CustomerID:   customerID,
		BrandID:      brandID,
		RelationType: CustomerBrandRelationOwner,
		Status:       CustomerBrandStatusEnabled,
		CreatedBy:    actorID,
	})
}

// EnsureOwnerRelation is the exported variant used by the brand service so a
// created brand is immediately visible to its owner customer.
func EnsureOwnerRelation(ctx context.Context, customerID, brandID, actorID int64) error {
	return ensureOwnerRelation(ctx, customerID, brandID, actorID)
}

// CustomerBrandRelationSummary renders "品牌所有者 · 品牌运营方" for lists.
func CustomerBrandRelationSummary(relations []*CustomerBrand) string {
	labels := make([]string, 0, len(relations))
	for _, relation := range relations {
		label := CustomerBrandRelationTypeLabel(relation.RelationType)
		if relation.Region != "" {
			label += "(" + relation.Region + ")"
		}
		labels = append(labels, label)
	}
	return strings.Join(labels, "、")
}
