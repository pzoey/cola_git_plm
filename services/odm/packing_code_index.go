// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"

	"gitea.dev/models/db"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
)

// Install MySQL's direct, byte-exact index after model sync, including on
// fresh installations that bypass versioned migrations.
func ensurePackingCodeIndex(ctx context.Context) error {
	if !setting.Database.Type.IsMySQL() {
		return nil
	}
	engine := db.GetEngine(ctx)
	var count struct{ N int64 }
	if _, err := engine.SQL(`SELECT COUNT(*) AS n FROM information_schema.COLUMNS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'odm_packing_unit'
			AND COLUMN_NAME = 'code' AND DATA_TYPE = 'varbinary' AND CHARACTER_MAXIMUM_LENGTH = 2048`).Get(&count); err != nil {
		return err
	}
	binaryCode := count.N != 0
	if _, err := engine.SQL(`SELECT COUNT(*) AS n FROM information_schema.STATISTICS
		WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'odm_packing_unit'
			AND INDEX_NAME = 'UQE_odm_packing_unit_code' AND NON_UNIQUE = 0`).Get(&count); err != nil {
		return err
	}
	hasUniqueIndex := count.N != 0
	if hasUniqueIndex && binaryCode {
		return nil
	}

	// HEX compares the original bytes even before the column has been
	// converted from a text collation to VARBINARY.
	var duplicate struct{ N int64 }
	found, err := engine.SQL("SELECT COUNT(*) AS n FROM odm_packing_unit GROUP BY HEX(code) HAVING COUNT(*) > 1 LIMIT 1").Get(&duplicate)
	if err != nil {
		return err
	}
	if found {
		// Do not make the rest of the system unavailable or choose between
		// physical cartons on startup. Scans still reject exact duplicates.
		log.Warn("Packing code unique index skipped: reconcile duplicate raw codes in odm_packing_unit and restart")
		return nil
	}
	const table = "ALTER TABLE odm_packing_unit "
	const binaryColumn = "MODIFY COLUMN code VARBINARY(2048) NOT NULL"
	const uniqueCode = "ADD UNIQUE KEY UQE_odm_packing_unit_code (code)"
	// Convert and index in one operation to avoid rebuilding the table twice.
	switch {
	case !binaryCode && !hasUniqueIndex:
		_, err = engine.Exec(table + binaryColumn + ", " + uniqueCode)
	case !binaryCode:
		_, err = engine.Exec(table + binaryColumn)
	default:
		_, err = engine.Exec(table + uniqueCode)
	}
	return err
}
