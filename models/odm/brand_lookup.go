// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"

	"gitea.dev/models/db"
)

// BrandCodeExists checks the business number uniqueness. Empty codes are
// allowed on legacy rows and never conflict.
func BrandCodeExists(ctx context.Context, code string, excludeID int64) (bool, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return false, nil
	}
	session := db.GetEngine(ctx).Where("brand_code = ?", code)
	if excludeID > 0 {
		session = session.And("id <> ?", excludeID)
	}
	count, err := session.Count(new(Brand))
	if err != nil {
		return false, fmt.Errorf("检查品牌编号失败: %w", err)
	}
	return count > 0, nil
}

// GetBrandByCode resolves a brand by its business number.
func GetBrandByCode(ctx context.Context, code string) (*Brand, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, nil
	}
	brand := new(Brand)
	has, err := db.GetEngine(ctx).Where("brand_code = ?", code).Get(brand)
	if err != nil {
		return nil, fmt.Errorf("按品牌编号查询失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return brand, nil
}

// BrandCustomerNames resolves the customer name of each relation, one query per
// page instead of one lookup per row.
func BrandRelationCustomerNames(ctx context.Context, relations []*CustomerBrand) (map[int64]string, error) {
	ids := make([]int64, 0, len(relations))
	seen := make(map[int64]struct{}, len(relations))
	for _, relation := range relations {
		if _, ok := seen[relation.CustomerID]; ok {
			continue
		}
		seen[relation.CustomerID] = struct{}{}
		ids = append(ids, relation.CustomerID)
	}
	return CustomerNameMap(ctx, ids)
}

// SetBrandOwnerCustomer fills the compatibility owner column. It is only used
// when a brand without an owner gains its first "owner" relation; the column is
// no longer a uniqueness constraint.
func SetBrandOwnerCustomer(ctx context.Context, brandID, customerID int64) error {
	if brandID <= 0 || customerID <= 0 {
		return fmt.Errorf("品牌或客户不正确")
	}
	_, err := db.GetEngine(ctx).
		ID(brandID).
		Cols("customer_id").
		Update(&Brand{CustomerID: customerID})
	if err != nil {
		return fmt.Errorf("更新品牌所属客户失败: %w", err)
	}
	return nil
}
