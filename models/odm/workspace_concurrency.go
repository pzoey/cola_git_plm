// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"

	"gitea.dev/models/db"
)

var ErrWorkspaceConflict = errors.New("工作区内容或状态已发生变化，请刷新后重试")

// WithProductVersionCoordination takes a database write lock on exactly one
// version. MySQL holds a row lock until commit/rollback (SQLite serializes its
// writers). A dead process loses the transaction lock; its durable activity slot
// and commit intent remain available to the explicit recovery path.
func WithProductVersionCoordination(ctx context.Context, versionID int64, fn func(context.Context, *ProductVersion) error) error {
	if versionID <= 0 {
		return fmt.Errorf("产品版本ID无效")
	}
	return db.WithTx(ctx, func(txCtx context.Context) error {
		affected, err := db.GetEngine(txCtx).ID(versionID).
			Incr("coordination_revision").NoAutoTime().Update(new(ProductVersion))
		if err != nil {
			return fmt.Errorf("获取产品版本协调锁失败: %w", err)
		}
		if affected != 1 {
			return fmt.Errorf("产品版本不存在")
		}
		version, err := GetProductVersionByID(txCtx, versionID)
		if err != nil {
			return err
		}
		return fn(txCtx, version)
	})
}

// CASWorkspaceEdit reserves the next content revision before any file/BOM write.
// The caller must keep content writes and the final hash in this transaction.
func CASWorkspaceEdit(ctx context.Context, workspaceID, expectedRevision int64) error {
	if !db.InTransaction(ctx) || workspaceID <= 0 || expectedRevision < 0 {
		return fmt.Errorf("工作区修订更新必须在有效事务内执行")
	}
	if expectedRevision == int64(1<<63-1) {
		return fmt.Errorf("工作区修订号已达到上限")
	}
	affected, err := db.GetEngine(ctx).
		Where("id = ? AND workspace_revision = ? AND status = ?", workspaceID, expectedRevision, "open").
		Cols("workspace_revision").Update(&CommitWorkspace{WorkspaceRevision: expectedRevision + 1})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrWorkspaceConflict
	}
	return nil
}

// AcquireWorkspaceActivity is atomic with the workspace freeze in the caller's
// transaction. Reentry is allowed only for this same workspace's recovery.
func AcquireWorkspaceActivity(ctx context.Context, versionID, workspaceID int64) error {
	if !db.InTransaction(ctx) || workspaceID <= 0 {
		return fmt.Errorf("活动批次获取必须在事务内执行")
	}
	affected, err := db.GetEngine(ctx).
		Where("id = ? AND active_release_id = 0 AND active_workspace_id = 0", versionID).
		Cols("active_workspace_id").Update(&ProductVersion{ActiveWorkspaceID: workspaceID})
	if err != nil {
		return err
	}
	if affected != 1 {
		return fmt.Errorf("当前产品版本已有审批、提交、恢复或发版活动批次")
	}
	return nil
}

func ReleaseWorkspaceActivity(ctx context.Context, versionID, workspaceID int64) error {
	if !db.InTransaction(ctx) || workspaceID <= 0 {
		return fmt.Errorf("活动批次释放必须在事务内执行")
	}
	affected, err := db.GetEngine(ctx).
		Where("id = ? AND active_workspace_id = ?", versionID, workspaceID).
		Cols("active_workspace_id").Update(&ProductVersion{ActiveWorkspaceID: 0})
	if err != nil {
		return err
	}
	if affected != 1 {
		return ErrWorkspaceConflict
	}
	return nil
}
