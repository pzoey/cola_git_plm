// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"fmt"
	"time"

	"gitea.dev/models/db"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/setting"
)

// SyncMenuResources mirrors the source menu registry into odm_menu_resource.
//
// The source is authoritative for code, name, parent, menu type, permission
// identifier, path, icon, component key, description and sort order. The sync
// never deletes rows, never touches the administrator-maintained enabled switch
// and marks menus the source no longer registers as unregistered, so a stale
// menu can never be granted again. The unique code makes every run idempotent.
func SyncMenuResources(ctx context.Context) error {
	if !setting.InstallLock {
		return nil
	}
	if err := ValidateMenuResourceRegistry(); err != nil {
		return err
	}

	definitions := ListMenuResourceDefinitions()
	if len(definitions) == 0 {
		return nil
	}

	created, updated, unchanged := 0, 0, 0
	err := db.WithTx(ctx, func(ctx context.Context) error {
		engine := db.GetEngine(ctx)
		codes := make([]string, 0, len(definitions))

		for _, def := range definitions {
			codes = append(codes, def.Code)

			existing := new(odm_model.MenuResource)
			has, err := engine.Where("code = ?", def.Code).Get(existing)
			if err != nil {
				return fmt.Errorf("读取菜单资源 %s 失败: %w", def.Code, err)
			}
			if !has {
				item := &odm_model.MenuResource{
					Code:         def.Code,
					Name:         def.Name,
					ParentCode:   def.ParentCode,
					MenuType:     def.MenuType,
					Perms:        def.Perms,
					Path:         def.Path,
					Icon:         def.Icon,
					ComponentKey: def.ComponentKey,
					Description:  def.Description,
					SortOrder:    def.SortOrder,
					Enabled:      true,
					Registered:   true,
				}
				if _, err := engine.Insert(item); err != nil {
					return fmt.Errorf("新增菜单资源 %s 失败: %w", def.Code, err)
				}
				created++
				continue
			}

			cols := changedMenuResourceColumns(existing, def)
			if len(cols) == 0 {
				unchanged++
				continue
			}
			cols = append(cols, "updated_at")
			if _, err := engine.ID(existing.ID).Cols(cols...).Update(&odm_model.MenuResource{
				Name:         def.Name,
				ParentCode:   def.ParentCode,
				MenuType:     def.MenuType,
				Perms:        def.Perms,
				Path:         def.Path,
				Icon:         def.Icon,
				ComponentKey: def.ComponentKey,
				Description:  def.Description,
				SortOrder:    def.SortOrder,
				Registered:   true,
				UpdatedAt:    time.Now(),
			}); err != nil {
				return fmt.Errorf("更新菜单资源 %s 失败: %w", def.Code, err)
			}
			updated++
		}

		// Menus the source no longer registers keep their grants but can not be
		// shown or granted again.
		if _, err := engine.Where("registered = ?", true).
			NotIn("code", codes).
			Cols("registered", "updated_at").
			Update(&odm_model.MenuResource{Registered: false, UpdatedAt: time.Now()}); err != nil {
			return fmt.Errorf("标记失效菜单资源失败: %w", err)
		}

		return nil
	})
	if err != nil {
		return err
	}

	log.Info("Menu resource registry synced: total=%d created=%d updated=%d unchanged=%d",
		len(definitions), created, updated, unchanged)
	return nil
}

// changedMenuResourceColumns lists the source-controlled columns whose value
// differs. enabled and created_at are intentionally excluded.
func changedMenuResourceColumns(existing *odm_model.MenuResource, def MenuResourceDefinition) []string {
	cols := make([]string, 0, 8)
	if existing.Name != def.Name {
		cols = append(cols, "name")
	}
	if existing.ParentCode != def.ParentCode {
		cols = append(cols, "parent_code")
	}
	if existing.MenuType != def.MenuType {
		cols = append(cols, "menu_type")
	}
	if existing.Perms != def.Perms {
		cols = append(cols, "perms")
	}
	if existing.Path != def.Path {
		cols = append(cols, "path")
	}
	if existing.Icon != def.Icon {
		cols = append(cols, "icon")
	}
	if existing.ComponentKey != def.ComponentKey {
		cols = append(cols, "component_key")
	}
	if existing.Description != def.Description {
		cols = append(cols, "description")
	}
	if existing.SortOrder != def.SortOrder {
		cols = append(cols, "sort_order")
	}
	if !existing.Registered {
		cols = append(cols, "registered")
	}
	return cols
}

// ListMenuResources returns every menu row for the read-only admin page, in
// tree order so each page is directly followed by its buttons.
func ListMenuResources(ctx context.Context) ([]*odm_model.MenuResource, error) {
	menus, err := odm_model.ListAllMenuResources(ctx)
	if err != nil {
		return nil, err
	}
	ordered := make([]*odm_model.MenuResource, 0, len(menus))
	var walk func(nodes []*MenuTreeNode)
	walk = func(nodes []*MenuTreeNode) {
		for _, node := range nodes {
			ordered = append(ordered, node.MenuResource)
			walk(node.Children)
		}
	}
	walk(buildMenuTree(menus))
	return ordered, nil
}

// SetMenuResourceEnabled switches one registered menu on or off.
func SetMenuResourceEnabled(ctx context.Context, doer *user_model.User, menuID int64, enabled bool) error {
	menu, err := odm_model.GetMenuResourceByID(ctx, menuID)
	if err != nil {
		return err
	}
	if menu == nil {
		return ErrMenuResourceNotFound
	}
	if !menu.Registered {
		return fmt.Errorf("该菜单已不在源码中注册，不能再启用")
	}
	if menu.Enabled == enabled {
		return nil
	}
	if err := odm_model.SetMenuResourceEnabled(ctx, menuID, enabled); err != nil {
		return err
	}
	RecordMenuResourceChange(ctx, doer, menu, enabled)
	return nil
}
