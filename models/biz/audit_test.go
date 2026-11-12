// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package biz

import (
	"context"
	"errors"
	"testing"

	"gitea.dev/models/db"
	"gitea.dev/models/unittest"

	_ "gitea.dev/models"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) {
	unittest.MainTest(m)
}

func TestOperationAuditTransaction(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	entry := func() *OperationAudit {
		return &OperationAudit{OrgID: 3, ActorID: 4, RepoID: 3, Action: "product.initialize", ResourceType: "product", ResourceID: "3", Outcome: "success"}
	}
	failure := errors.New("business write failed")
	err := db.WithTx(ctx, func(ctx context.Context) error {
		require.NoError(t, RecordOperation(ctx, entry()))
		return failure
	})
	require.ErrorIs(t, err, failure)
	count, err := db.GetEngine(ctx).Count(new(OperationAudit))
	require.NoError(t, err)
	assert.Zero(t, count)
	require.NoError(t, db.WithTx(ctx, func(ctx context.Context) error {
		return RecordOperation(ctx, entry())
	}))
	var saved OperationAudit
	found, err := db.GetEngine(ctx).Where("org_id = ?", 3).Get(&saved)
	require.NoError(t, err)
	require.True(t, found)
	assert.Positive(t, saved.CreatedUnix)
	assert.EqualValues(t, 4, saved.ActorID)
	assert.Equal(t, "product.initialize", saved.Action)

	invalid := entry()
	invalid.OrgID = 0
	require.Error(t, RecordOperation(ctx, invalid))
	invalid = entry()
	invalid.Outcome = "unknown"
	require.Error(t, RecordOperation(ctx, invalid))
}
