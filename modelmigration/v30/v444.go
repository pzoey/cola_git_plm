// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v30

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"
	"gitea.dev/modules/setting"
)

// RenameODMRequirementToWorkItem renames the internal work-item tables and
// their foreign key columns from「需求」to「工作事项」. Existing rows keep
// their IDs and values. The migration is safe to re-run: a finished rename
// is skipped, a half-finished one continues from the remaining names.
func RenameODMRequirementToWorkItem(ctx context.Context, x base.EngineMigration) error {
	tables := [][2]string{
		{"odm_requirement_process_template", "odm_work_item_process_template"},
		{"odm_requirement_process_instance", "odm_work_item_process_instance"},
		{"odm_requirement_process_item", "odm_work_item_process_item"},
		{"odm_requirement_followup_type", "odm_work_item_followup_type"},
		{"odm_requirement_confirmation", "odm_work_item_confirmation"},
		{"odm_requirement_attachment", "odm_work_item_attachment"},
		{"odm_requirement_followup", "odm_work_item_followup"},
		{"odm_requirement_lead", "odm_work_item_lead"},
		{"odm_requirement_type", "odm_work_item_type"},
		{"odm_requirement_bom", "odm_work_item_bom"},
		{"odm_project_requirement", "odm_work_item"},
	}
	for _, pair := range tables {
		if err := renameODMTableV444(ctx, x, pair[0], pair[1]); err != nil {
			return err
		}
	}

	columns := [][3]string{
		{"odm_work_item", "source_requirement_id", "source_work_item_id"},
		{"odm_work_item", "requirement_type_id", "work_item_type_id"},
		{"odm_work_item_followup", "requirement_id", "work_item_id"},
		{"odm_work_item_confirmation", "requirement_id", "work_item_id"},
		{"odm_work_item_lead", "requirement_id", "work_item_id"},
		{"odm_work_item_attachment", "requirement_id", "work_item_id"},
		{"odm_work_item_bom", "requirement_id", "work_item_id"},
		{"odm_work_item_process_template", "requirement_type_id", "work_item_type_id"},
		{"odm_work_item_process_instance", "requirement_id", "work_item_id"},
		{"odm_work_item_process_instance", "requirement_type_id", "work_item_type_id"},
		{"odm_work_item_process_item", "requirement_id", "work_item_id"},
		{"odm_project_task", "requirement_id", "work_item_id"},
		{"odm_business_event", "requirement_id", "work_item_id"},
		{"odm_lead", "requirement_id", "work_item_id"},
	}
	for _, item := range columns {
		if err := renameODMColumnV444(ctx, x, item[0], item[1], item[2]); err != nil {
			return err
		}
	}
	return nil
}

func renameODMTableV444(ctx context.Context, x base.EngineMigration, oldName, newName string) error {
	hasNew, err := x.IsTableExist(newName)
	if err != nil {
		return fmt.Errorf("检查表 %s 失败: %w", newName, err)
	}
	hasOld, err := x.IsTableExist(oldName)
	if err != nil {
		return fmt.Errorf("检查表 %s 失败: %w", oldName, err)
	}
	if hasNew && !hasOld {
		return nil
	}
	if !hasOld {
		return fmt.Errorf("缺少表 %s，无法改名为 %s", oldName, newName)
	}
	if hasNew && hasOld {
		return fmt.Errorf("表 %s 与 %s 同时存在，请先核对后再迁移", oldName, newName)
	}
	var sql string
	if setting.Database.Type.IsMSSQL() {
		sql = fmt.Sprintf("sp_rename '%s', '%s'", oldName, newName)
	} else {
		sql = fmt.Sprintf("ALTER TABLE `%s` RENAME TO `%s`", oldName, newName)
	}
	if setting.Database.Type.IsMySQL() {
		sql = fmt.Sprintf("RENAME TABLE `%s` TO `%s`", oldName, newName)
	}
	if _, err := x.Exec(sql); err != nil {
		return fmt.Errorf("将表 %s 改名为 %s 失败: %w", oldName, newName, err)
	}
	return nil
}

func renameODMColumnV444(ctx context.Context, x base.EngineMigration, table, oldName, newName string) error {
	hasTable, err := x.IsTableExist(table)
	if err != nil {
		return fmt.Errorf("检查表 %s 失败: %w", table, err)
	}
	if !hasTable {
		return fmt.Errorf("缺少表 %s，无法将列 %s 改名为 %s", table, oldName, newName)
	}
	hasNew, err := x.Dialect().IsColumnExist(x.DB(), ctx, table, newName)
	if err != nil {
		return fmt.Errorf("检查表 %s 列 %s 失败: %w", table, newName, err)
	}
	hasOld, err := x.Dialect().IsColumnExist(x.DB(), ctx, table, oldName)
	if err != nil {
		return fmt.Errorf("检查表 %s 列 %s 失败: %w", table, oldName, err)
	}
	if hasNew && !hasOld {
		return nil
	}
	if !hasOld {
		return fmt.Errorf("表 %s 没有列 %s，无法改名为 %s", table, oldName, newName)
	}
	if hasNew && hasOld {
		return fmt.Errorf("表 %s 同时存在列 %s 与 %s", table, oldName, newName)
	}
	var sql string
	switch {
	case setting.Database.Type.IsMSSQL():
		sql = fmt.Sprintf("sp_rename '%s.%s', '%s', 'COLUMN'", table, oldName, newName)
	case setting.Database.Type.IsMySQL():
		sql = fmt.Sprintf("ALTER TABLE `%s` RENAME COLUMN `%s` TO `%s`", table, oldName, newName)
	default:
		sql = fmt.Sprintf("ALTER TABLE `%s` RENAME COLUMN `%s` TO `%s`", table, oldName, newName)
	}
	if _, err := x.Exec(sql); err != nil {
		return fmt.Errorf("将表 %s 列 %s 改名为 %s 失败: %w", table, oldName, newName, err)
	}
	return nil
}
