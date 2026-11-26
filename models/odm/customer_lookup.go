// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"strings"

	"gitea.dev/models/db"
)

// GetCustomerByCode resolves a customer by its unique code. A missing customer
// returns (nil, nil) so import and duplicate checks can branch without parsing
// error strings.
func GetCustomerByCode(ctx context.Context, code string) (*Customer, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, nil
	}
	customer := new(Customer)
	has, err := db.GetEngine(ctx).Where("customer_code = ?", code).Get(customer)
	if err != nil {
		return nil, fmt.Errorf("按客户编码查询失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return customer, nil
}

// GetCustomerByNameIgnoreCase resolves a customer by its name. A missing
// customer returns (nil, nil).
func GetCustomerByNameIgnoreCase(ctx context.Context, name string) (*Customer, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	customer := new(Customer)
	has, err := db.GetEngine(ctx).
		Where("LOWER(customer_name) = ?", strings.ToLower(name)).
		OrderBy("id").
		Get(customer)
	if err != nil {
		return nil, fmt.Errorf("按客户名称查询失败: %w", err)
	}
	if !has {
		return nil, nil
	}
	return customer, nil
}

// FindCustomerByCodeOrName is the import duplicate check: the legacy customer
// code wins, the name is the fallback.
func FindCustomerByCodeOrName(ctx context.Context, code, name string) (*Customer, error) {
	customer, err := GetCustomerByCode(ctx, code)
	if err != nil || customer != nil {
		return customer, err
	}
	return GetCustomerByNameIgnoreCase(ctx, name)
}

// CustomerNameMap resolves customer ids to names in one query.
func CustomerNameMap(ctx context.Context, ids []int64) (map[int64]string, error) {
	names := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return names, nil
	}
	customers := make([]*Customer, 0, len(ids))
	if err := db.GetEngine(ctx).In("id", ids).Find(&customers); err != nil {
		return nil, fmt.Errorf("读取客户名称失败: %w", err)
	}
	for _, customer := range customers {
		names[customer.ID] = customer.CustomerName
	}
	return names, nil
}

// ListSubCustomers lists the direct sub-customers of a parent customer.
func ListSubCustomers(ctx context.Context, parentID int64) ([]*Customer, error) {
	customers := make([]*Customer, 0)
	if parentID <= 0 {
		return customers, nil
	}
	if err := db.GetEngine(ctx).
		Where("parent_id = ?", parentID).
		Asc("customer_name").
		Find(&customers); err != nil {
		return nil, fmt.Errorf("读取上级客户的下级客户失败: %w", err)
	}
	return customers, nil
}

// SetCustomerParent changes the parent link. A customer cannot be its own
// parent and the direct cycle (A -> B -> A) is rejected.
func SetCustomerParent(ctx context.Context, customerID, parentID int64) error {
	if customerID <= 0 {
		return fmt.Errorf("客户ID不正确")
	}
	if parentID == customerID {
		return fmt.Errorf("上级客户不能是客户自身")
	}
	if parentID > 0 {
		parent, err := GetCustomerByID(ctx, parentID)
		if err != nil {
			return fmt.Errorf("上级客户不存在")
		}
		if parent.ParentID == customerID {
			return fmt.Errorf("上级客户与当前客户互为上级，请调整后再保存")
		}
	}
	_, err := db.GetEngine(ctx).
		ID(customerID).
		Cols("parent_id").
		Update(&Customer{ParentID: parentID})
	if err != nil {
		return fmt.Errorf("更新上级客户失败: %w", err)
	}
	return nil
}
