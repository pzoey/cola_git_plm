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

	"github.com/stretchr/testify/require"
)

func TestMailPaginationDropsRetiredProcessStatus(t *testing.T) {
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
		require.False(t, link.Query().Has("process_status"))
		for _, key := range []string{"account_id", "q", "unread"} {
			require.Equal(t, query.Get(key), link.Query().Get(key))
		}
	}
}

func TestMailConversionRetiredHTTP(t *testing.T) {
	for _, suffix := range []string{"messages/8/process-status", "messages/8/to-requirement", "messages/8/to-followup", "accounts/4/requirement-automation"} {
		ctx, resp := contexttest.MockContext(t, "POST /user/settings/mail/"+suffix)
		MailConversionRetired(ctx)
		require.Equal(t, http.StatusGone, resp.Code)
	}
}
