// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"net/http"
	"net/url"
	"testing"

	"gitea.dev/services/context"
	"gitea.dev/services/contexttest"
	"github.com/stretchr/testify/require"
)

func TestCustomerOwnerInputIDs(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want int64
	}{
		{"", 0}, {"0", 0}, {"9", 9}, {"abc", -1}, {"9.5", -1}, {"-1", -1}, {"9223372036854775808", -1},
	} {
		ctx, _ := contexttest.MockContext(t, "POST /-/admin/odm/customers/new")
		contexttest.MockRequestPostForm(ctx.Req, url.Values{"owner_id": {tc.raw}})
		require.Equal(t, tc.want, readCustomerInput(ctx).OwnerID, "raw owner_id=%q", tc.raw)
	}
}

func TestCustomerTeamHandlersDenyAnonymous(t *testing.T) {
	for name, handler := range map[string]func(*context.Context){
		"owner": CustomerOwnerUpdate, "add": CustomerTeamMemberAdd, "remove": CustomerTeamMemberRemove,
	} {
		t.Run(name, func(t *testing.T) {
			ctx, response := contexttest.MockContext(t, "POST /odm/customers/1/"+name)
			handler(ctx)
			require.Equal(t, http.StatusForbidden, response.Code)
			require.Empty(t, response.Header().Get("Location"))
		})
	}
}
