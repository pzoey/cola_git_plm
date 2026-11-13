// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package migrate

import (
	"context"
	"fmt"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"
	"gitea.dev/modules/timeutil"

	"xorm.io/xorm"
)

const LatestVersion int64 = 6

const schemaName = "cola"

func CurrentVersion(ctx context.Context, x db.EngineMigration) (int64, error) {
	exists, err := x.IsTableExist(new(biz.SchemaVersion))
	if err != nil || !exists {
		return 0, err
	}
	var version biz.SchemaVersion
	found, err := x.Context(ctx).Where("name = ?", schemaName).Get(&version)
	if err != nil || !found {
		return 0, err
	}
	return version.Version, nil
}

func EnsureUpToDate(ctx context.Context, x db.EngineMigration) error {
	version, err := CurrentVersion(ctx, x)
	if err != nil {
		return err
	}
	if version != LatestVersion {
		return fmt.Errorf("business schema version %d differs from expected %d; run gitea migrate with this build", version, LatestVersion)
	}
	return nil
}

type migration func(context.Context, db.EngineMigration) error

func Migrate(ctx context.Context, x db.EngineMigration) error {
	return run(ctx, x, []migration{createOperationAudit, createMaterial, createIssueType, createProduct, createProductInitialization, createDraft})
}

// The caller holds Gitea's global migration lock across native and business migrations.
func run(ctx context.Context, x db.EngineMigration, steps []migration) error {
	version, err := CurrentVersion(ctx, x)
	if err != nil {
		return err
	}
	if version < 0 || version > int64(len(steps)) {
		return fmt.Errorf("unsupported business schema version %d for build version %d", version, len(steps))
	}
	if version == int64(len(steps)) {
		return nil
	}
	if _, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(biz.SchemaVersion)); err != nil {
		return err
	}
	exists, err := x.Context(ctx).Where("name = ?", schemaName).Exist(new(biz.SchemaVersion))
	if err != nil {
		return err
	}
	if !exists {
		if _, err := x.Context(ctx).Insert(&biz.SchemaVersion{Name: schemaName}); err != nil {
			return err
		}
	}
	for next := version; next < int64(len(steps)); next++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := steps[next](ctx, x); err != nil {
			return fmt.Errorf("run: business migration %d: %w", next+1, err)
		}
		updated, err := x.Context(ctx).Where("name = ? AND version = ?", schemaName, next).
			Cols("version").Update(&biz.SchemaVersion{Version: next + 1})
		if err != nil {
			return err
		}
		if updated != 1 {
			return fmt.Errorf("business schema changed during migration %d", next+1)
		}
	}
	return nil
}

type operationAuditV1 struct {
	ID           int64              `xorm:"pk autoincr"`
	OrgID        int64              `xorm:"INDEX NOT NULL"`
	RepoID       int64              `xorm:"INDEX"`
	ActorID      int64              `xorm:"INDEX NOT NULL"`
	Action       string             `xorm:"VARCHAR(64) NOT NULL"`
	ResourceType string             `xorm:"VARCHAR(64) NOT NULL"`
	ResourceID   string             `xorm:"VARCHAR(128) NOT NULL"`
	Outcome      string             `xorm:"VARCHAR(16) NOT NULL"`
	RequestID    string             `xorm:"VARCHAR(64) INDEX"`
	CreatedUnix  timeutil.TimeStamp `xorm:"created INDEX NOT NULL"`
}

func (*operationAuditV1) TableName() string {
	return "biz_operation_audit"
}

func createOperationAudit(_ context.Context, x db.EngineMigration) error {
	_, err := x.SyncWithOptions(xorm.SyncOptions{IgnoreDropIndices: true}, new(operationAuditV1))
	return err
}
