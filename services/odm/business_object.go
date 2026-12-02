// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
)

// SyncBusinessObjects mirrors the source registry into odm_business_object.
//
// The source is authoritative for code, name, description, model, table,
// object type, permission support, resolver key and sort order. The sync never
// touches the administrator-maintained enabled switch, never deletes rows and
// marks objects that the source no longer registers as unregistered. The unique
// code makes every run idempotent.
func SyncBusinessObjects(ctx context.Context) error {
	if !setting.InstallLock {
		return nil
	}
	if err := ValidateBusinessObjectRegistry(); err != nil {
		return err
	}

	definitions := ListBusinessObjectDefinitions()
	if len(definitions) == 0 {
		return nil
	}

	created, updated, unchanged := 0, 0, 0
	err := db.WithTx(ctx, func(ctx context.Context) error {
		engine := db.GetEngine(ctx)
		codes := make([]string, 0, len(definitions))

		for _, def := range definitions {
			codes = append(codes, def.Code)

			existing := new(odm_model.BusinessObject)
			has, err := engine.Where("code = ?", def.Code).Get(existing)
			if err != nil {
				return fmt.Errorf("读取业务对象 %s 失败: %w", def.Code, err)
			}
			if !has {
				item := &odm_model.BusinessObject{
					Code:                   def.Code,
					Name:                   def.Name,
					Description:            def.Description,
					ModelName:              def.ModelName,
					DBTableName:            def.TableName,
					ObjectType:             def.ObjectType,
					ParentObjectCode:       def.ParentObjectCode,
					SupportsDataPermission: def.SupportsDataPermission,
					ResolverKey:            def.ResolverKey,
					SupportsApproval:       def.SupportsApproval,
					SupportsChangeHistory:  def.SupportsChangeHistory,
					Enabled:                true,
					Registered:             true,
					SortOrder:              def.SortOrder,
				}
				if _, err := engine.Insert(item); err != nil {
					return fmt.Errorf("新增业务对象 %s 失败: %w", def.Code, err)
				}
				created++
				continue
			}

			cols := changedBusinessObjectColumns(existing, def)
			if len(cols) == 0 {
				unchanged++
				continue
			}
			cols = append(cols, "updated_at")
			if _, err := engine.ID(existing.ID).Cols(cols...).Update(&odm_model.BusinessObject{
				Name:                   def.Name,
				Description:            def.Description,
				ModelName:              def.ModelName,
				DBTableName:            def.TableName,
				ObjectType:             def.ObjectType,
				ParentObjectCode:       def.ParentObjectCode,
				SupportsDataPermission: def.SupportsDataPermission,
				ResolverKey:            def.ResolverKey,
				SupportsApproval:       def.SupportsApproval,
				SupportsChangeHistory:  def.SupportsChangeHistory,
				SortOrder:              def.SortOrder,
				Registered:             true,
				UpdatedAt:              time.Now(),
			}); err != nil {
				return fmt.Errorf("更新业务对象 %s 失败: %w", def.Code, err)
			}
			updated++
		}

		// Objects the source no longer registers keep their history but lose
		// the registered flag.
		if _, err := engine.Where("registered = ?", true).
			NotIn("code", codes).
			Cols("registered", "updated_at").
			Update(&odm_model.BusinessObject{Registered: false, UpdatedAt: time.Now()}); err != nil {
			return fmt.Errorf("标记失效业务对象失败: %w", err)
		}

		return nil
	})
	if err != nil {
		return err
	}

	log.Info("Business object registry synced: total=%d created=%d updated=%d unchanged=%d",
		len(definitions), created, updated, unchanged)
	// Column definitions reference the objects, so they follow the objects.
	return SyncBusinessObjectColumns(ctx)
}

// changedBusinessObjectColumns lists the source-controlled columns whose value
// differs. enabled and created_at are intentionally excluded.
func changedBusinessObjectColumns(existing *odm_model.BusinessObject, def BusinessObjectDefinition) []string {
	cols := make([]string, 0, 10)
	if existing.Name != def.Name {
		cols = append(cols, "name")
	}
	if existing.Description != def.Description {
		cols = append(cols, "description")
	}
	if existing.ModelName != def.ModelName {
		cols = append(cols, "model_name")
	}
	if existing.DBTableName != def.TableName {
		cols = append(cols, "table_name")
	}
	if existing.ObjectType != def.ObjectType {
		cols = append(cols, "object_type")
	}
	if existing.ParentObjectCode != def.ParentObjectCode {
		cols = append(cols, "parent_object_code")
	}
	if existing.SupportsDataPermission != def.SupportsDataPermission {
		cols = append(cols, "supports_data_permission")
	}
	if existing.ResolverKey != def.ResolverKey {
		cols = append(cols, "resolver_key")
	}
	if existing.SupportsApproval != def.SupportsApproval {
		cols = append(cols, "supports_approval")
	}
	if existing.SupportsChangeHistory != def.SupportsChangeHistory {
		cols = append(cols, "supports_change_history")
	}
	if existing.SortOrder != def.SortOrder {
		cols = append(cols, "sort_order")
	}
	if !existing.Registered {
		cols = append(cols, "registered")
	}
	return cols
}

// ListBusinessObjects is the service entry used by the admin page.
func ListBusinessObjects(ctx context.Context, opts odm_model.BusinessObjectListOptions) ([]*odm_model.BusinessObject, int64, error) {
	return odm_model.ListBusinessObjects(ctx, opts)
}

// CountBusinessObjectsByRegistration returns registered / unregistered totals.
func CountBusinessObjectsByRegistration(ctx context.Context, registered bool) (int64, error) {
	return odm_model.CountBusinessObjectsByRegistration(ctx, registered)
}

// BusinessObjectNameMap returns code -> name for every registration row.
func BusinessObjectNameMap(ctx context.Context) (map[string]string, error) {
	return odm_model.BusinessObjectNameMap(ctx)
}
