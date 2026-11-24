// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package v29

import (
	"gitea.dev/modelmigration/migrationtest"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestAddPersonalMail(t *testing.T) {
	x, cleanup := migrationtest.PrepareTestEnv(t, 0)
	defer cleanup()
	if x == nil || t.Failed() {
		return
	}
	require.NoError(t, AddPersonalMail(t.Context(), x))
	a := &mailAccountV391{UserID: 42, Name: "mail", Address: "a@example.test", Provider: "custom", SyncKey: "sync", IntervalMinutes: 5}
	_, err := x.Insert(a)
	require.NoError(t, err)
	c := &mailCredentialV391{AccountID: a.ID, IMAPCipher: "cipher"}
	_, err = x.Insert(c)
	require.NoError(t, err)
	m := &mailMessageV391{UserID: 42, AccountID: a.ID, UniqueKey: "in:sync:1:1", Direction: "in", Status: "received"}
	_, err = x.Insert(m)
	require.NoError(t, err)
	attachment := &mailAttachmentV391{MessageID: m.ID, Name: "one.txt", UUID: "random-storage-key", Size: 5}
	_, err = x.Insert(attachment)
	require.NoError(t, err)
	require.NoError(t, AddPersonalMail(t.Context(), x), "migration is restartable without dropping data")
	duplicate := *m
	duplicate.ID = 0
	_, err = x.Insert(&duplicate)
	require.Error(t, err, "account + UID identity is unique")
	duplicate.UniqueKey = "in:sync:2:1"
	_, err = x.Insert(&duplicate)
	require.NoError(t, err, "UIDVALIDITY changes preserve both messages")
	a.ID = 0
	a.UserID = 43
	a.SyncKey = "other"
	_, err = x.Insert(a)
	require.NoError(t, err)
	duplicate.ID = 0
	duplicate.AccountID = a.ID
	duplicate.UniqueKey = m.UniqueKey
	_, err = x.Insert(&duplicate)
	require.NoError(t, err, "UIDs in different accounts are independent")
	count, err := x.Count(new(mailCredentialV391))
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
	count, err = x.Count(new(mailAttachmentV391))
	require.NoError(t, err)
	require.EqualValues(t, 1, count)
}
