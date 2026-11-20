// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"context"
	"fmt"

	"gitea.dev/modelmigration/base"

	"xorm.io/xorm"
)

type workspaceV382 struct {
	ID                int64  `xorm:"pk autoincr"`
	ProductVersionID  int64  `xorm:"NOT NULL INDEX(workspace_version_status)"`
	Status            string `xorm:"VARCHAR(20) NOT NULL INDEX(workspace_version_status)"`
	WorkspaceRevision int64  `xorm:"NOT NULL DEFAULT 0"`
	ContentHash       string `xorm:"VARCHAR(64)"`
	FrozenRevision    int64  `xorm:"NOT NULL DEFAULT 0"`
	FrozenContentHash string `xorm:"VARCHAR(64)"`
}

func (workspaceV382) TableName() string { return "odm_commit_workspace" }

type productVersionV382 struct {
	ID                   int64 `xorm:"pk autoincr"`
	ActiveReleaseID      int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	ActiveWorkspaceID    int64 `xorm:"NOT NULL DEFAULT 0 INDEX"`
	CoordinationRevision int64 `xorm:"NOT NULL DEFAULT 0"`
}

func (productVersionV382) TableName() string { return "odm_product_version" }

// AddODMWorkspaceConcurrency preserves history and adopts only an unambiguous
// legacy activity. Rerunning the migration never clears an existing lock.
func AddODMWorkspaceConcurrency(_ context.Context, x base.EngineMigration) error {
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(workspaceV382), new(productVersionV382)); err != nil {
		return err
	}
	sess := x.NewSession()
	defer sess.Close()
	if err := sess.Begin(); err != nil {
		return err
	}
	active := make([]*workspaceV382, 0)
	if err := sess.In("status", "committing", "recovery_required", "pending_approval", "approved_pending_commit").Asc("id").Find(&active); err != nil {
		return err
	}
	byVersion := make(map[int64]int64)
	for _, workspace := range active {
		if previous, exists := byVersion[workspace.ProductVersionID]; exists {
			return fmt.Errorf("W09迁移: 产品版本%d存在多个历史活动Workspace（%d、%d），请先明确恢复批次；未覆盖历史状态", workspace.ProductVersionID, previous, workspace.ID)
		}
		byVersion[workspace.ProductVersionID] = workspace.ID
	}
	for versionID, workspaceID := range byVersion {
		version := new(productVersionV382)
		has, err := sess.ID(versionID).Get(version)
		if err != nil {
			return err
		}
		if !has || version.ActiveReleaseID != 0 || (version.ActiveWorkspaceID != 0 && version.ActiveWorkspaceID != workspaceID) {
			return fmt.Errorf("W09迁移: 产品版本%d历史活动批次冲突或版本缺失，未自动解除锁定", versionID)
		}
		if version.ActiveWorkspaceID == workspaceID {
			continue
		}
		affected, err := sess.Where("id = ? AND active_workspace_id = 0 AND active_release_id = 0", versionID).
			Cols("active_workspace_id").Update(&productVersionV382{ActiveWorkspaceID: workspaceID})
		if err != nil {
			return err
		}
		if affected != 1 {
			return fmt.Errorf("W09迁移: 产品版本%d活动批次已变化", versionID)
		}
	}
	return sess.Commit()
}
