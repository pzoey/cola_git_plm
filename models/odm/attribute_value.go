// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
)

type AttributeValue struct {
	ID int64 `xorm:"pk autoincr"`

	ProductID        int64 `xorm:"NOT NULL DEFAULT 0"`
	ProductVersionID int64 `xorm:"NOT NULL DEFAULT 0"`

	AttributeID int64 `xorm:"NOT NULL INDEX"`

	ValueJSON string `xorm:"TEXT"`

	CreatedAt time.Time `xorm:"created"`
	UpdatedAt time.Time `xorm:"updated"`
}

func (AttributeValue) TableName() string {
	return "odm_attribute_value"
}

func init() {
	db.RegisterModel(new(AttributeValue))
}

// CreateAttributeValues creates product attribute values.
func CreateAttributeValues(
	ctx context.Context,
	values []*AttributeValue,
) error {
	if len(values) == 0 {
		return nil
	}

	for _, value := range values {
		if value == nil ||
			value.ProductID <= 0 ||
			value.AttributeID <= 0 {
			return fmt.Errorf("CreateAttributeValues: invalid attribute value")
		}
	}

	_, err := db.GetEngine(ctx).Insert(&values)
	if err != nil {
		return fmt.Errorf("CreateAttributeValues: %w", err)
	}

	return nil
}

// ListProductAttributeValues returns product-level attribute values.
func ListProductAttributeValues(
	ctx context.Context,
	productID int64,
) ([]*AttributeValue, error) {
	if productID <= 0 {
		return nil, fmt.Errorf("ListProductAttributeValues: invalid product ID")
	}

	values := make([]*AttributeValue, 0)

	err := db.GetEngine(ctx).
		Where("product_id = ?", productID).
		And("(product_version_id = 0 OR product_version_id IS NULL)").
		Asc("id").
		Find(&values)
	if err != nil {
		return nil, fmt.Errorf("ListProductAttributeValues: %w", err)
	}

	return values, nil
}
