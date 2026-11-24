// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package v29

import (
	"testing"
	"time"

	"gitea.dev/modelmigration/migrationtest"

	"github.com/stretchr/testify/require"
)

func TestAddMailProcessStatus(t *testing.T) {
	x, cleanup := migrationtest.PrepareTestEnv(t, 0)
	defer cleanup()
	if x == nil || t.Failed() {
		return
	}
	require.NoError(t, AddPersonalMail(t.Context(), x))
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, direction := range []string{"in", "out"} {
		_, err := x.NoAutoTime().Insert(&mailMessageV391{UserID: 42, AccountID: 1, UniqueKey: direction, Direction: direction, Status: "received", IsRead: true, Subject: "保留主题", TextBody: "保留正文", UpdatedAt: old})
		require.NoError(t, err)
	}
	_, err := x.Insert(&mailAttachmentV391{MessageID: 1, Name: "保留附件", UUID: "unchanged", Size: 5})
	require.NoError(t, err)
	require.NoError(t, AddMailProcessStatus(t.Context(), x))
	var rows []mailMessageV392
	require.NoError(t, x.Asc("id").Find(&rows))
	require.Len(t, rows, 2)
	for _, m := range rows {
		require.Equal(t, "pending", m.ProcessStatus)
		require.True(t, m.ProcessUpdatedAt.IsZero())
	}
	_, err = x.ID(rows[0].ID).Cols("process_status", "process_updated_at").Update(&mailMessageV392{ProcessStatus: "processed", ProcessUpdatedAt: old})
	require.NoError(t, err)
	_, err = x.ID(rows[1].ID).Cols("process_status").Update(&mailMessageV392{ProcessStatus: ""})
	require.NoError(t, err)
	require.NoError(t, AddMailProcessStatus(t.Context(), x), "restart must not reset explicit states")
	rows = nil
	require.NoError(t, x.Asc("id").Find(&rows))
	require.Equal(t, "processed", rows[0].ProcessStatus)
	require.True(t, rows[0].ProcessUpdatedAt.Equal(old))
	require.Equal(t, "pending", rows[1].ProcessStatus)
	var original []mailMessageV391
	require.NoError(t, x.Asc("id").Find(&original))
	for _, m := range original {
		require.Equal(t, "保留主题", m.Subject)
		require.Equal(t, "保留正文", m.TextBody)
		require.Equal(t, "received", m.Status)
		require.True(t, m.IsRead)
		require.True(t, m.UpdatedAt.Equal(old))
	}
	duplicate := original[0]
	duplicate.ID = 0
	_, err = x.Insert(&duplicate)
	require.Error(t, err, "existing mail identity index is preserved")
	fresh := &mailMessageV391{UserID: 42, AccountID: 1, UniqueKey: "new", Direction: "in", Status: "received"}
	_, err = x.Insert(fresh)
	require.NoError(t, err, "old insert paths use the database default")
	loaded := &mailMessageV392{}
	has, err := x.ID(fresh.ID).Get(loaded)
	require.NoError(t, err)
	require.True(t, has)
	require.Equal(t, "pending", loaded.ProcessStatus)
	count, err := x.Count(new(mailAttachmentV391))
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
}
