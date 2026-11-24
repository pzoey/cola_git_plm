// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package setting

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	"gitea.dev/services/contexttest"
	mail_service "gitea.dev/services/mail"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/require"
)

func TestMailProcessStatusHTTP(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	m := &mail_model.Message{UserID: 1, AccountID: 1, UniqueKey: "process-http", Direction: "in", Status: "received", ProcessStatus: "pending"}
	_, err := db.GetEngine(t.Context()).Insert(m)
	require.NoError(t, err)
	path := "/user/settings/mail/messages/" + mailTestID(m.ID)
	for _, tc := range []struct {
		status string
		code   int
	}{{"invalid", 400}, {"failed", 400}, {"processing", 303}, {"processed", 303}, {"ignored", 400}, {"pending", 303}} {
		ctx, resp := contexttest.MockContext(t, path+"/process-status")
		ctx.Doer = &user_model.User{ID: 1}
		chi.RouteContext(ctx.Req.Context()).URLParams.Add("id", mailTestID(m.ID))
		ctx.Req.Form.Set("process_status", tc.status)
		MailProcessStatus(ctx)
		require.Equal(t, tc.code, resp.Code)
		if tc.code == http.StatusSeeOther {
			require.Equal(t, path, resp.Header().Get("Location"))
			detail, _ := contexttest.MockContext(t, path)
			detail.Doer = ctx.Doer
			chi.RouteContext(detail.Req.Context()).URLParams.Add("id", mailTestID(m.ID))
			MailDetail(detail)
			require.Equal(t, tc.status, detail.Data["MailMessage"].(*mail_model.Message).ProcessStatus)
			rows, total, err := mail_service.Messages(t.Context(), 1, mail_service.ListOptions{ProcessStatus: tc.status})
			require.NoError(t, err)
			require.EqualValues(t, 1, total)
			require.Equal(t, tc.status, rows[0].ProcessStatus)
		}
	}
	ctx, resp := contexttest.MockContext(t, "/user/settings/mail?process_status=bad")
	ctx.Doer = &user_model.User{ID: 1}
	MailList(ctx)
	require.Equal(t, http.StatusBadRequest, resp.Code)
}

func TestMailProcessStatusPaginationPreservesFilters(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	a := &mail_model.Account{UserID: 1, Name: "mail", Address: "user1@example.test", Provider: "custom", SyncKey: "pagination"}
	_, err := db.GetEngine(t.Context()).Insert(a)
	require.NoError(t, err)
	for i := 0; i < 41; i++ {
		_, err = db.GetEngine(t.Context()).Insert(&mail_model.Message{UserID: 1, AccountID: a.ID, UniqueKey: fmt.Sprint(i), Direction: "in", Subject: "打样需求", Status: "received", ProcessStatus: "pending"})
		require.NoError(t, err)
	}
	query := url.Values{"account_id": {mailTestID(a.ID)}, "folder": {"in"}, "q": {"打样"}, "unread": {"true"}, "process_status": {"pending"}, "page": {"2"}}
	ctx, resp := contexttest.MockContext(t, "/user/settings/mail?"+query.Encode())
	ctx.Doer = &user_model.User{ID: 1}
	MailList(ctx)
	require.Equal(t, http.StatusOK, resp.Code)
	require.EqualValues(t, 41, ctx.Data["MailTotal"])
	for _, name := range []string{"MailPrevious", "MailNext"} {
		link, err := url.Parse(ctx.Data[name].(string))
		require.NoError(t, err)
		for _, key := range []string{"account_id", "folder", "q", "unread", "process_status"} {
			require.Equal(t, query.Get(key), link.Query().Get(key))
		}
	}
}
