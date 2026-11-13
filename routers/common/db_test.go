// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package common

import (
	"path/filepath"
	"testing"

	"gitea.dev/modelmigration"
	"gitea.dev/models/biz"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/test"
	biz_migrate "gitea.dev/services/biz/migrate"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"xorm.io/xorm"
	"xorm.io/xorm/names"
)

func TestBusinessSchemaAutoMigrationDisabled(t *testing.T) {
	defer test.MockVariableValue(&setting.Database.AutoMigration, false)()
	x, err := xorm.NewEngine("sqlite3", filepath.Join(t.TempDir(), "migration-test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, x.Close()) })
	x.SetMapper(names.GonicMapper{})
	require.NoError(t, x.Sync(new(modelmigration.Version)))
	_, err = x.Insert(&modelmigration.Version{Version: modelmigration.ExpectedDBVersion()})
	require.NoError(t, err)
	require.Error(t, migrateWithSetting(t.Context(), x))
	exists, err := x.IsTableExist(new(biz.SchemaVersion))
	require.NoError(t, err)
	assert.False(t, exists)
	require.NoError(t, biz_migrate.Migrate(t.Context(), x))
	require.NoError(t, migrateWithSetting(t.Context(), x))
}
