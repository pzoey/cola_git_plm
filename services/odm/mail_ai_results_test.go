// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"testing"
	"time"

	mail_model "gitea.dev/models/mail"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"
	mail_service "gitea.dev/services/mail"

	"github.com/stretchr/testify/require"
)

func TestMailAIResultsScopedAndVersioned(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	m := &mail_model.Message{ID: 2911, AccountID: 2912, UserID: 1}
	for _, text := range []string{"first", "second"} {
		run := &odm_model.AIInteraction{
			BusinessType: "mail", BusinessID: m.ID, Scenario: "mail_summarize",
			InitiatorID: m.UserID, Status: "reply", StartedAt: time.Now(),
		}
		require.NoError(t, odm_model.InsertAIInteraction(ctx, run))
		require.NoError(t, finishMailAIRun(ctx, m, 0, run, &MailReaderAIPreview{Text: text}))
	}
	history, latest, err := readMailAIResult(ctx, m, "mail_summarize", 0, 0)
	require.NoError(t, err)
	require.Len(t, history.Versions, 2)
	require.Equal(t, latest.ID, history.Versions[0].ID)
	require.JSONEq(t, `{"text":"second","truncated":false}`, latest.ResultJSON)

	_, first, err := readMailAIResult(ctx, m, "mail_summarize", 0, history.Versions[1].ID)
	require.NoError(t, err)
	require.JSONEq(t, `{"text":"first","truncated":false}`, first.ResultJSON)

	for _, other := range []*mail_model.Message{
		{ID: m.ID, AccountID: m.AccountID, UserID: 2},
		{ID: m.ID, AccountID: m.AccountID + 1, UserID: m.UserID},
		{ID: m.ID + 1, AccountID: m.AccountID, UserID: m.UserID},
	} {
		_, _, err := readMailAIResult(ctx, other, "mail_summarize", 0, first.ID)
		require.ErrorIs(t, err, mail_service.ErrNotFound)
	}
	_, _, err = readMailAIResult(ctx, m, "mail_translate", 0, first.ID)
	require.ErrorIs(t, err, mail_service.ErrNotFound)
	_, _, err = readMailAIResult(ctx, m, "mail_summarize", 1, first.ID)
	require.ErrorIs(t, err, mail_service.ErrNotFound)
}
