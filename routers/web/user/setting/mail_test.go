// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package setting

import (
	"bytes"
	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	"gitea.dev/services/context"
	"gitea.dev/services/contexttest"
	mail_service "gitea.dev/services/mail"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"net/http"
	"strconv"
	"testing"
)

func TestPersonalMailHTTPIsolation(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	old := storage.Attachments
	t.Cleanup(func() { storage.Attachments = old })
	local, err := storage.NewLocalStorage(t.Context(), &setting.Storage{Path: t.TempDir()})
	require.NoError(t, err)
	storage.Attachments = local
	a := &mail_model.Account{UserID: 1, Name: "private", Address: "user1@example.test", Provider: "custom", SyncKey: uuid.NewString(), IntervalMinutes: 5}
	_, err = db.GetEngine(t.Context()).Insert(a)
	require.NoError(t, err)
	m := &mail_model.Message{UserID: 1, AccountID: a.ID, UniqueKey: "private", Direction: "in", Status: "received", ProcessStatus: "pending", Subject: "private subject", HTMLBody: `<script>steal()</script><img src="https://tracker.test/p"><p>安全内容</p>`}
	_, err = db.GetEngine(t.Context()).Insert(m)
	require.NoError(t, err)
	file := &mail_model.Attachment{MessageID: m.ID, UUID: uuid.NewString(), Name: "private.txt", MIMEType: "text/plain", Size: 7}
	_, err = db.GetEngine(t.Context()).Insert(file)
	require.NoError(t, err)
	_, err = storage.Attachments.Save(mail_service.ObjectPath(file.UUID), bytes.NewReader([]byte("private")), 7)
	require.NoError(t, err)
	for _, handler := range []struct {
		name string
		fn   func(*context.Context)
	}{{"old-detail", MailDetail}, {"workspace", MailList}, {"html", MailHTML}, {"download", MailDownload}, {"read", MailRead}} {
		for _, userID := range []int64{1, 2} {
			t.Run(handler.name+map[int64]string{1: "/owner", 2: "/other"}[userID], func(t *testing.T) {
				path := "/user/settings/mail/messages/" + mailTestID(m.ID)
				if handler.name == "workspace" {
					path = "/user/settings/mail?message_id=" + mailTestID(m.ID)
				}
				ctx, resp := contexttest.MockContext(t, path)
				if handler.name == "workspace" || handler.name == "read" {
					ctx.Req.Header.Set(mailWorkspaceHeader, "1")
				}
				ctx.Doer = &user_model.User{ID: userID}
				route := chi.RouteContext(ctx.Req.Context())
				route.URLParams.Add("id", mailTestID(m.ID))
				route.URLParams.Add("attachment_id", mailTestID(file.ID))
				ctx.Req.Form.Set("read", "true")
				handler.fn(ctx)
				if userID == 2 {
					require.Equal(t, http.StatusNotFound, resp.Code)
					require.NotContains(t, resp.Body.String(), "private subject")
					require.NotContains(t, resp.Body.String(), "安全内容")
					return
				}
				require.Less(t, resp.Code, 400)
				switch handler.name {
				case "old-detail":
					require.Contains(t, resp.Header().Get("Location"), "message_id="+mailTestID(m.ID))
				case "workspace":
					require.Equal(t, "no-store", resp.Header().Get("Cache-Control"))
					require.Equal(t, m.ID, ctx.Data["MailMessage"].(*mail_model.Message).ID)
				case "read":
					require.Equal(t, http.StatusNoContent, resp.Code)
				case "html":
					require.NotContains(t, resp.Body.String(), "<script>")
					require.NotContains(t, resp.Body.String(), "tracker.test")
					require.Contains(t, resp.Body.String(), "安全内容")
					require.Contains(t, resp.Header().Get("Content-Security-Policy"), "sandbox")
					require.Equal(t, "no-store", resp.Header().Get("Cache-Control"))
				case "download":
					require.Equal(t, "private", resp.Body.String())
					require.Contains(t, resp.Header().Get("Content-Disposition"), "attachment")
					require.Contains(t, resp.Header().Get("Cache-Control"), "no-store")
				}
			})
		}
	}
	ctx, resp := contexttest.MockContext(t, "/user/settings/mail/accounts?id="+mailTestID(a.ID))
	ctx.Doer = &user_model.User{ID: 2}
	MailAccounts(ctx)
	require.Equal(t, http.StatusNotFound, resp.Code)
}

func mailTestID(id int64) string { return strconv.FormatInt(id, 10) }
