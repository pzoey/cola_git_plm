// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package migrate

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"gitea.dev/models/biz"
	"gitea.dev/models/db"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"xorm.io/xorm"
	"xorm.io/xorm/names"
)

func testEngine(t *testing.T) *xorm.Engine {
	t.Helper()
	x, err := xorm.NewEngine("sqlite3", filepath.Join(t.TempDir(), "business.db"))
	require.NoError(t, err)
	x.SetMapper(names.GonicMapper{})
	t.Cleanup(func() { require.NoError(t, x.Close()) })
	return x
}

func TestBusinessMigration(t *testing.T) {
	x := testEngine(t)
	ctx := t.Context()
	require.Error(t, EnsureUpToDate(ctx, x))
	exists, err := x.IsTableExist(new(biz.SchemaVersion))
	require.NoError(t, err)
	assert.False(t, exists, "version check must not create tables")
	require.NoError(t, Migrate(ctx, x))
	require.NoError(t, EnsureUpToDate(ctx, x))
	product := &biz.Product{OrgID: 3, RepoID: 42, Code: "PRODUCT", Name: "Preserved", OwnerID: 2, Version: 1}
	_, err = x.Insert(product)
	require.NoError(t, err)
	require.NoError(t, Migrate(ctx, x))
	var saved biz.Product
	found, err := x.ID(product.ID).Get(&saved)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "Preserved", saved.Name)
	entry := &biz.OperationAudit{OrgID: 3, ActorID: 4, Action: "material.create", ResourceType: "material", ResourceID: "1", Outcome: "success"}
	_, err = x.Insert(entry)
	require.NoError(t, err)
	require.NoError(t, Migrate(ctx, x))
	count, err := x.Count(new(biz.OperationAudit))
	require.NoError(t, err)
	assert.EqualValues(t, 1, count)
	count, err = x.Count(new(biz.SchemaVersion))
	require.NoError(t, err)
	assert.EqualValues(t, 1, count)
	_, err = x.Where("name = ?", schemaName).Cols("version").Update(&biz.SchemaVersion{Version: LatestVersion + 1})
	require.NoError(t, err)
	require.Error(t, Migrate(ctx, x))
	require.Error(t, EnsureUpToDate(ctx, x))
}

func TestMigrationRecovery(t *testing.T) {
	x := testEngine(t)
	ctx := t.Context()
	failure := errors.New("interrupted after schema creation")
	err := run(ctx, x, []migration{func(ctx context.Context, x db.EngineMigration) error {
		require.NoError(t, createOperationAudit(ctx, x))
		return failure
	}})
	require.ErrorIs(t, err, failure)
	version, err := CurrentVersion(ctx, x)
	require.NoError(t, err)
	assert.Zero(t, version)
	require.NoError(t, Migrate(ctx, x))
	require.NoError(t, EnsureUpToDate(ctx, x))
}

func TestMigrationDoesNotTouchNativeVersion(t *testing.T) {
	x := testEngine(t)
	ctx := t.Context()
	type Version struct {
		ID      int64 `xorm:"pk autoincr"`
		Version int64
	}
	require.NoError(t, x.Sync(new(Version)))
	_, err := x.Insert(&Version{Version: 369})
	require.NoError(t, err)
	require.NoError(t, Migrate(ctx, x))
	var native Version
	found, err := x.Get(&native)
	require.NoError(t, err)
	require.True(t, found)
	assert.EqualValues(t, 369, native.Version)
}

func TestProductInitializationUpgrade(t *testing.T) {
	x := testEngine(t)
	ctx := t.Context()
	require.NoError(t, run(ctx, x, []migration{createOperationAudit, createMaterial, createIssueType, createProduct}))
	_, err := x.Insert(&biz.Product{OrgID: 3, RepoID: 3, Code: "KEEP", Name: "Existing", OwnerID: 2, Version: 1})
	require.NoError(t, err)
	require.NoError(t, Migrate(ctx, x))
	count, err := x.Count(new(biz.Product))
	require.NoError(t, err)
	assert.EqualValues(t, 1, count)
	count, err = x.Count(new(biz.ProductInitialization))
	require.NoError(t, err)
	assert.Zero(t, count, "schema upgrade does not initialize enterprise data")
	require.NoError(t, Migrate(ctx, x))
}

func TestDraftUpgrade(t *testing.T) {
	x := testEngine(t)
	ctx := t.Context()
	require.NoError(t, run(ctx, x, []migration{createOperationAudit, createMaterial, createIssueType, createProduct, createProductInitialization}))
	_, err := x.Insert(&biz.ProductInitialization{OrgID: 3, RequestID: "previous-initialization", Code: "KEEP", Name: "Existing product", OwnerID: 2, ActorID: 2, Stage: "READY"})
	require.NoError(t, err)
	require.NoError(t, Migrate(ctx, x))
	require.NoError(t, Migrate(ctx, x))
	count, err := x.Count(new(biz.ProductInitialization))
	require.NoError(t, err)
	assert.EqualValues(t, 1, count)
	count, err = x.Count(new(biz.Draft))
	require.NoError(t, err)
	assert.Zero(t, count)
	count, err = x.Count(new(biz.DraftSave))
	require.NoError(t, err)
	assert.Zero(t, count)
}
