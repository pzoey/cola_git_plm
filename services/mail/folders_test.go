// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package mail

import (
	"testing"

	mail_model "gitea.dev/models/mail"

	"github.com/stretchr/testify/require"
)

func TestLocalFoldersKeepSourceAndRestoreArchive(t *testing.T) {
	a := mailEnv(t)
	ctx := t.Context()
	msg := &mail_model.Message{AccountID: a.ID, UserID: a.UserID, UniqueKey: "local-view", Direction: "in", Status: "received", Subject: "keep source"}
	require.NoError(t, persistMessage(ctx, msg, nil, nil))
	_, err := SetLocalMailView(ctx, a.UserID+1, msg.ID, "trash")
	require.ErrorIs(t, err, ErrNotFound)
	for _, op := range []string{"star", "archive", "trash"} {
		_, err = SetLocalMailView(ctx, a.UserID, msg.ID, op)
		require.NoError(t, err)
	}
	for _, folder := range []string{"in", "archive", "starred"} {
		_, n, err := Messages(ctx, a.UserID, ListOptions{AccountID: a.ID, Direction: folder})
		require.NoError(t, err)
		require.Zero(t, n)
	}
	_, n, err := Messages(ctx, a.UserID, ListOptions{AccountID: a.ID, Direction: "trash"})
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	restore, err := SetLocalMailView(ctx, a.UserID, msg.ID, "restore")
	require.NoError(t, err)
	require.True(t, restore.Starred)
	require.True(t, restore.Archived)
	require.False(t, restore.Trashed)
	require.Equal(t, msg.Subject, restore.Subject)
	require.Equal(t, msg.UniqueKey, restore.UniqueKey)
	require.Equal(t, "archive", PrimaryFolder(restore))
}

func TestRelatedMailMatchesHeadersNotSubjectsAndRespectsAccount(t *testing.T) {
	a := mailEnv(t)
	ctx := t.Context()
	insert := func(owner, account int64, key, header, parent, refs string) *mail_model.Message {
		t.Helper()
		m := &mail_model.Message{AccountID: account, UserID: owner, UniqueKey: key, Direction: "in", Status: "received",
			Subject: "Same subject", MessageID: header, InReplyTo: parent, ReferenceIDs: refs}
		require.NoError(t, persistMessage(ctx, m, nil, nil))
		return m
	}
	root := insert(a.UserID, a.ID, "root", "<root_1@example.test>", "", "")
	parent := insert(a.UserID, a.ID, "middle", "<middle@example.test>", "<root_1@example.test>", "")
	leaf := insert(a.UserID, a.ID, "leaf", "<leaf@example.test>", "", "<root_1@example.test> <middle@example.test>")
	insert(a.UserID, a.ID, "same-subject", "<unrelated@example.test>", "", "")
	insert(a.UserID, a.ID, "wildcard", "<wildcard@example.test>", "<roota1@example.test>", "")
	insert(a.UserID, a.ID+100, "other-account", "<other@example.test>", "<root_1@example.test>", "")
	insert(a.UserID+100, a.ID, "other-owner", "<private@example.test>", "<root_1@example.test>", "")
	related, err := RelatedMail(ctx, a.UserID, leaf)
	require.NoError(t, err)
	require.Len(t, related, 2)
	require.Equal(t, root.ID, related[0].ID)
	require.Equal(t, parent.ID, related[1].ID)
	require.Equal(t, "<root_1@example.test> <middle@example.test> <leaf@example.test>", ReplyReferences(leaf))
}

func TestParseRetainsMessageReferences(t *testing.T) {
	raw := []byte("From: a@example.test\r\nTo: b@example.test\r\nSubject: hello\r\nMessage-ID: <m@example.test>\r\nIn-Reply-To: <p@example.test>\r\nReferences: <r@example.test>\r\n <p@example.test>\r\n\r\nHello")
	parsed, err := Parse(raw)
	require.NoError(t, err)
	require.Equal(t, "<r@example.test> <p@example.test>", parsed.Message.ReferenceIDs)
}

func TestMailAttachmentFilterRespectsMailboxAndKeyword(t *testing.T) {
	a := mailEnv(t)
	ctx := t.Context()
	add := func(owner, account int64, subject string, files []File) {
		t.Helper()
		m := &mail_model.Message{AccountID: account, UserID: owner, UniqueKey: subject,
			Direction: "in", Status: "received", Subject: subject}
		require.NoError(t, persistMessage(ctx, m, files, nil))
	}
	files := []File{{Name: "brief.txt", MIMEType: "text/plain", Data: []byte("sample")}}
	add(a.UserID, a.ID, "inquiry file", files)
	add(a.UserID, a.ID, "inquiry plain", nil)
	add(a.UserID, a.ID, "other file", files)
	add(a.UserID, a.ID+100, "inquiry elsewhere", files)
	add(a.UserID+100, a.ID, "inquiry other user", files)
	rows, count, err := Messages(ctx, a.UserID, ListOptions{
		AccountID: a.ID, Direction: "in", Query: "inquiry", HasAttachments: true,
	})
	require.NoError(t, err)
	require.Equal(t, int64(1), count)
	require.Len(t, rows, 1)
	require.Equal(t, "inquiry file", rows[0].Subject)
}
