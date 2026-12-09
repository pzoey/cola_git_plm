// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm/schemas"
)

// AllowUnboundODMProductRepository removes only the NOT NULL constraint.
// Keep the existing unique index and every assigned repository ID unchanged.
func AllowUnboundODMProductRepository(ctx context.Context, x base.EngineMigration) error {
	const table = "odm_product"
	var ddl string
	switch x.Dialect().URI().DBType {
	case schemas.MYSQL:
		ddl = "ALTER TABLE odm_product MODIFY COLUMN repo_id BIGINT NULL"
	case schemas.SQLITE, schemas.POSTGRES:
		// Both SQLite drivers pinned in go.mod include ALTER COLUMN support (3.53+).
		// This preserves the table, indexes, triggers and existing IDs in place.
		ddl = "ALTER TABLE odm_product ALTER COLUMN repo_id DROP NOT NULL"
	default:
		// Leave other backends on the existing lifecycle. In particular,
		// SQL Server would need a filtered unique index to allow multiple NULLs.
		return nil
	}

	exists, err := x.IsTableExist(table)
	if err != nil || !exists {
		return err // A missing table is created from the current model by schema sync.
	}
	_, columns, err := x.Dialect().GetColumns(x.DB(), ctx, table)
	if err != nil {
		return fmt.Errorf("inspect ODM product repository column: %w", err)
	}
	col, ok := columns["repo_id"]
	if !ok {
		return fmt.Errorf("ODM product repository column is missing")
	}
	if col.Nullable {
		return nil
	}
	if _, err := x.Context(ctx).Exec(ddl); err != nil {
		return fmt.Errorf("make ODM product repository nullable: %w", err)
	}
	return nil
}
