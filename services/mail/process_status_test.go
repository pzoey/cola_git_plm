// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package mail

import (
	"strconv"
	"testing"
	"time"

	audit_model "gitea.dev/models/audit"
	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/services/audit"

	"github.com/stretchr/testify/require"
)

func TestMailProcessStatusTransitionsAndIsolation(t *testing.T) {
	a := mailEnv(t)
	ctx := audit.WithDoer(t.Context(), &user_model.User{ID: 42, Name: "mail-owner"})
	m := &mail_model.Message{UserID: 42, AccountID: a.ID, UniqueKey: "in:process", Direction: "in", Status: "received", Subject: "客户打样", TextBody: "邮件正文"}
	require.NoError(t, persistMessage(ctx, m, nil, nil))
	stored, err := Message(ctx, 42, m.ID)
	require.NoError(t, err)
	require.Equal(t, "pending", stored.ProcessStatus)
	require.True(t, stored.ProcessUpdatedAt.IsZero())
	allowed := map[string][]string{
		"pending":    {"processing", "processed", "ignored"},
		"processing": {"processed", "pending", "failed"},
		"failed":     {"pending", "processing"},
		"processed":  {"pending"},
		"ignored":    {"pending"},
	}
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, from := range []string{"pending", "processing", "processed", "ignored", "failed"} {
		for _, to := range []string{"pending", "processing", "processed", "ignored", "failed", "sent", "", "invalid"} {
			t.Run(from+"/"+to, func(t *testing.T) {
				_, err := db.GetEngine(ctx).ID(m.ID).NoAutoTime().Cols("process_status", "process_updated_at", "updated_at").
					Update(&mail_model.Message{ProcessStatus: from, ProcessUpdatedAt: old, UpdatedAt: old})
				require.NoError(t, err)
				valid := from == to
				for _, target := range allowed[from] {
					valid = valid || target == to
				}
				err = ChangeProcessStatus(ctx, 42, m.ID, to)
				if valid {
					require.NoError(t, err)
				} else {
					require.Error(t, err)
				}
				after, err := Message(ctx, 42, m.ID)
				require.NoError(t, err)
				if valid && from != to {
					require.Equal(t, to, after.ProcessStatus)
					require.True(t, after.ProcessUpdatedAt.After(old))
				} else {
					require.Equal(t, from, after.ProcessStatus)
					require.True(t, after.ProcessUpdatedAt.Equal(old))
				}
				require.True(t, after.UpdatedAt.Equal(old), "business changes must not alter the SMTP recovery clock")
				require.Equal(t, "received", after.Status)
				require.Equal(t, m.Subject, after.Subject)
				require.Equal(t, m.TextBody, after.TextBody)
				require.False(t, after.IsRead)
			})
		}
	}
	require.ErrorIs(t, ChangeProcessStatus(ctx, 43, m.ID, "pending"), ErrNotFound)
	require.ErrorIs(t, ChangeProcessStatus(ctx, 0, m.ID, "pending"), ErrNotFound)
	require.ErrorIs(t, ChangeProcessStatus(ctx, 42, m.ID+1000, "pending"), ErrNotFound)
	require.NoError(t, ChangeProcessStatus(ctx, 42, m.ID, "pending"))
	require.NoError(t, MarkRead(ctx, 42, m.ID, true))
	after, err := Message(ctx, 42, m.ID)
	require.NoError(t, err)
	require.Equal(t, "pending", after.ProcessStatus)
	require.NoError(t, ChangeProcessStatus(ctx, 42, m.ID, "processed"))
	require.NoError(t, MarkRead(ctx, 42, m.ID, false))
	after, err = Message(ctx, 42, m.ID)
	require.NoError(t, err)
	require.Equal(t, "processed", after.ProcessStatus)
}

func TestMailProcessStatusCombinedFilters(t *testing.T) {
	a := mailEnv(t)
	ctx := t.Context()
	for i := 0; i < 27; i++ {
		m := &mail_model.Message{UserID: 42, AccountID: a.ID, UniqueKey: "filter:" + strconv.Itoa(i), Direction: "in", Subject: "打样需求", ProcessStatus: "pending", Status: "received"}
		switch i {
		case 21:
			m.ProcessStatus = "processed"
		case 22:
			m.Subject = "其他邮件"
		case 23:
			m.IsRead = true
		case 24:
			m.UserID = 43
		case 25:
			m.AccountID = a.ID + 1
		case 26:
			m.Direction = "out"
		}
		require.NoError(t, persistMessage(ctx, m, nil, nil))
	}
	opts := ListOptions{AccountID: a.ID, Query: "打样", ProcessStatus: "pending", Unread: true, Page: 1}
	rows, total, err := Messages(ctx, 42, opts)
	require.NoError(t, err)
	require.EqualValues(t, 21, total)
	require.Len(t, rows, 20)
	firstID := rows[len(rows)-1].ID
	opts.Page = 2
	rows, total, err = Messages(ctx, 42, opts)
	require.NoError(t, err)
	require.EqualValues(t, 21, total)
	require.Len(t, rows, 1)
	require.Less(t, rows[0].ID, firstID)
	opts.Page = 1
	opts.ProcessStatus = "processed"
	rows, total, err = Messages(ctx, 42, opts)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, "processed", rows[0].ProcessStatus)
	opts.ProcessStatus = "processing"
	_, total, err = Messages(ctx, 42, opts)
	require.NoError(t, err)
	require.Zero(t, total)
	opts.ProcessStatus = "invalid"
	_, _, err = Messages(ctx, 42, opts)
	require.ErrorIs(t, err, ErrInvalidProcessStatus)
}

func TestMailProcessStatusAuditAndSendRecovery(t *testing.T) {
	a := mailEnv(t)
	previous := setting.Audit.RecordOutput
	t.Cleanup(func() { setting.Audit.RecordOutput = previous })
	setting.Audit.RecordOutput = setting.AuditRecordOutputDatabase
	ctx := audit.WithDoer(t.Context(), &user_model.User{ID: 42, Name: "mail-owner"})
	old := time.Now().Add(-time.Hour)
	m := &mail_model.Message{UserID: 42, AccountID: a.ID, UniqueKey: "out:process-audit", Direction: "out", Status: "sending", ProcessStatus: "pending", UpdatedAt: old, Subject: "private subject", TextBody: "private body"}
	_, err := db.GetEngine(ctx).NoAutoTime().Insert(m)
	require.NoError(t, err)
	require.NoError(t, ChangeProcessStatus(ctx, 42, m.ID, "processing"))
	require.NoError(t, ChangeProcessStatus(ctx, 42, m.ID, "processing"), "duplicate submissions do not create another event")
	require.ErrorIs(t, ChangeProcessStatus(ctx, 42, m.ID, "invalid"), ErrInvalidProcessStatus)
	var events []*audit_model.Event
	require.NoError(t, db.GetEngine(ctx).Where("action = ?", audit_model.UserMailProcessStatus).Find(&events))
	require.Len(t, events, 1)
	require.EqualValues(t, 42, events[0].ActorID)
	require.EqualValues(t, 42, events[0].ScopeID)
	metadata := audit_model.DecodeMetadata(events[0].Metadata)
	require.Equal(t, "pending", metadata["from_status"])
	require.Equal(t, "processing", metadata["to_status"])
	require.NotContains(t, events[0].Metadata, "private")
	require.NoError(t, RecoverInterruptedSends(ctx))
	after, err := Message(ctx, 42, m.ID)
	require.NoError(t, err)
	require.Equal(t, "unknown", after.Status)
	require.Equal(t, "processing", after.ProcessStatus)
	require.False(t, after.ProcessUpdatedAt.IsZero())
}
