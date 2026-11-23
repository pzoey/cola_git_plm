// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"fmt"
	"strings"
	"time"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm/schemas"
)

type requirementFollowupAuditV385 struct {
	CreatedAt time.Time `xorm:"created"`
}

func (requirementFollowupAuditV385) TableName() string {
	return "odm_requirement_followup"
}

type requirementConfirmationAuditV385 struct {
	CreatedAt time.Time `xorm:"created"`
}

func (requirementConfirmationAuditV385) TableName() string {
	return "odm_requirement_confirmation"
}

// FixODMRequirementAuditTimestamps corrects the BIGINT audit columns created by
// migration 384. The runtime models use time.Time for both fields.
func FixODMRequirementAuditTimestamps(ctx context.Context, x base.EngineMigration) error {
	for _, bean := range []any{new(requirementFollowupAuditV385), new(requirementConfirmationAuditV385)} {
		table, err := x.TableInfo(bean)
		if err != nil {
			return err
		}
		column := table.GetColumn("created_at")
		if column == nil {
			return fmt.Errorf("%s.created_at is missing", table.Name)
		}

		switch x.Dialect().URI().DBType {
		case schemas.SQLITE:
			// SQLite's integer-affinity column accepts datetime text from
			// the runtime model without loss; it cannot be altered in place.
			continue
		case schemas.MYSQL:
			// MySQL's implicit BIGINT -> DATETIME conversion does not preserve
			// Unix timestamps. Use an intermediate column to retain values.
			if _, err := x.Exec("ALTER TABLE `" + table.Name + "` ADD COLUMN `created_at_datetime` DATETIME NULL"); err != nil {
				return fmt.Errorf("add timestamp column to %s: %w", table.Name, err)
			}
			// XORM's integer-created timestamps are Unix seconds. An empty or
			// zero column remains unset, rather than becoming a fake date.
			rows, err := x.Query("SELECT id, created_at FROM `" + table.Name + "` WHERE created_at IS NOT NULL AND created_at <> 0")
			if err != nil {
				return err
			}
			for _, row := range rows {
				raw := strings.TrimSpace(string(row["created_at"]))
				var epoch int64
				if _, err := fmt.Sscan(raw, &epoch); err != nil || epoch < 946684800 || epoch > 253402300799 {
					return fmt.Errorf("invalid Unix timestamp in %s.created_at (id=%s): %q", table.Name, row["id"], raw)
				}
				date := time.Unix(epoch, 0).UTC().Format("2006-01-02 15:04:05")
				if _, err := x.Exec("UPDATE `"+table.Name+"` SET `created_at_datetime` = ? WHERE id = ?", date, row["id"]); err != nil {
					return fmt.Errorf("convert %s.created_at: %w", table.Name, err)
				}
			}
			if _, err := x.Exec("ALTER TABLE `" + table.Name + "` DROP COLUMN `created_at`, CHANGE COLUMN `created_at_datetime` `created_at` DATETIME NULL"); err != nil {
				return fmt.Errorf("replace %s.created_at: %w", table.Name, err)
			}
		default:
			if err := base.ModifyColumn(ctx, x, table.Name, column); err != nil {
				return fmt.Errorf("change %s.created_at: %w", table.Name, err)
			}
		}
	}
	return nil
}
