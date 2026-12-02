// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
)

// DropODMAttributeTables drops the early key-value attribute library: the
// attribute definitions, the category bindings and the per-attribute values.
// Product, product version and material extension fields are stored only in
// the record's schema_version and ext_json, defined by the category Schema.
// The menu, button and business object rows of the removed pages are marked
// unregistered by the startup sync, so no row is touched here.
func DropODMAttributeTables(_ context.Context, x base.EngineMigration) error {
	for _, table := range []string{"odm_attribute_value", "odm_category_attribute", "odm_attribute"} {
		exists, err := x.IsTableExist(table)
		if err != nil {
			return fmt.Errorf("检查表 %s 失败: %w", table, err)
		}
		if !exists {
			continue
		}
		if err := x.DropTables(table); err != nil {
			return fmt.Errorf("删除表 %s 失败: %w", table, err)
		}
	}
	return nil
}
