// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package mail

import (
	"testing"
	"time"

	mail_model "gitea.dev/models/mail"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestReplyAllUsesReplyToAndExcludesEveryOwnMailbox(t *testing.T) {
	m := &mail_model.Message{Direction: "in", ReplyTo: "Replies <reply@example.test>", FromAddress: "notify@example.test",
		ToAddresses: "me@example.test, peer@example.test", CcAddresses: "ME2@example.test, PEER@example.test, reply@example.test, qa@example.test"}
	accounts := []*mail_model.Account{{Address: "me@example.test"}, {Address: "me2@example.test"}}
	to, cc := ReplyRecipients(m, accounts, true)
	_, tos, err := parseAddresses(to, true)
	require.NoError(t, err)
	_, ccs, err := parseAddresses(cc, false)
	require.NoError(t, err)
	require.Equal(t, []string{"reply@example.test"}, tos)
	require.Equal(t, []string{"peer@example.test", "qa@example.test"}, ccs)
}

func TestPrivateDraftRevisionAndFiles(t *testing.T) {
	a := mailEnv(t)
	ctx := t.Context()
	in := ComposeInput{AccountID: a.ID, Token: uuid.NewString(), Body: "未填写主题与收件人",
		Files: []File{{Name: "draft.txt", MIMEType: "text/plain", Data: []byte("draft attachment")}}}
	d, err := SaveDraft(ctx, a.UserID, in)
	require.NoError(t, err)
	_, err = Draft(ctx, a.UserID+1, d.ID)
	require.ErrorIs(t, err, ErrNotFound)
	current := ComposeFromDraft(d)
	files, err := loadDraftFilesForSend(ctx, a.UserID, current, MaxMessageBytes)
	require.NoError(t, err)
	require.Equal(t, in.Files, files)
	current.Body = "修改后的草稿"
	saved, err := SaveDraft(ctx, a.UserID, current)
	require.NoError(t, err)
	require.Equal(t, int64(2), saved.Revision)
	_, err = SaveDraft(ctx, a.UserID, current)
	require.ErrorIs(t, err, ErrDraftConflict)
	require.ErrorIs(t, DiscardDraft(ctx, a.UserID, d.ID, current.DraftRevision), ErrDraftConflict)
	require.NoError(t, DiscardDraft(ctx, a.UserID, d.ID, saved.Revision))
	_, err = Draft(ctx, a.UserID, d.ID)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestRichMIMEIncludesPlainTextAndBlocksEmbeddedResources(t *testing.T) {
	const source = "**Important**\n\n![tracker](https://example.test/pixel)\n\n[x](javascript:bad)\n\n<script>bad</script>"
	safe, err := renderRichMail(source)
	require.NoError(t, err)
	require.Contains(t, safe, "<strong>Important</strong>")
	require.NotContains(t, safe, "<img")
	require.NotContains(t, safe, "<script")
	require.NotContains(t, safe, "javascript:")
	a := &mail_model.Account{Address: "sender@example.test"}
	m := &mail_model.Message{MessageID: "<m@example.test>", ToAddresses: "receiver@example.test", Subject: "Test",
		TextBody: "Important", HTMLBody: safe, CreatedAt: time.Now()}
	raw, err := buildMIME(a, m, []File{{Name: "test.txt", MIMEType: "text/plain", Data: []byte("file")}})
	require.NoError(t, err)
	require.Contains(t, string(raw), "multipart/alternative")
	parsed, err := Parse(raw)
	require.NoError(t, err)
	require.Contains(t, parsed.Message.TextBody, "Important")
	require.Contains(t, parsed.Message.HTMLBody, "<strong>Important</strong>")
	require.Len(t, parsed.Files, 1)
	require.Equal(t, "test.txt", parsed.Files[0].Name)
}
