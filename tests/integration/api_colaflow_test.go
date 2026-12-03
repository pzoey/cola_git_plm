// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package integration

import (
	"fmt"
	"net/http"
	"testing"

	auth_model "gitea.dev/models/auth"
	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/tests"

	"github.com/stretchr/testify/require"
)

func TestAPIColaFlow(t *testing.T) {
	defer tests.PrepareTestEnv(t)()
	ctx := t.Context()
	token := getUserToken(t, "user2", auth_model.AccessTokenScopeWriteUser)
	readToken := getUserToken(t, "user2", auth_model.AccessTokenScopeReadUser)
	otherToken := getUserToken(t, "user4", auth_model.AccessTokenScopeWriteUser)
	const base = "/api/v1/colaflow"

	account := &mail_model.Account{UserID: 2, Name: "Demo", Address: "demo@example.test", Provider: "custom", SyncKey: "test"}
	require.NoError(t, db.Insert(ctx, account))
	message := &mail_model.Message{
		UserID: 2, AccountID: account.ID, UniqueKey: "in:test", Direction: "in", Status: "received",
		ProcessStatus: mail_model.ProcessPending, FromAddress: "Customer <customer@example.test>",
	}
	require.NoError(t, db.Insert(ctx, message))
	mailURL := fmt.Sprintf("%s/mail/%d", base, message.ID)
	MakeRequest(t, NewRequest(t, "GET", mailURL), http.StatusUnauthorized)
	resp := MakeRequest(t, NewRequest(t, "GET", mailURL).AddTokenAuth(readToken), http.StatusOK)
	detail := DecodeJSON(t, resp, map[string]any{})
	require.Equal(t, "customer@example.test", detail["sender_email"])

	legacyMailURL := fmt.Sprintf("/api/v1/cola-plm/mail/%d", message.ID)
	MakeRequest(t, NewRequest(t, "GET", legacyMailURL), http.StatusUnauthorized)
	legacyResp := MakeRequest(t, NewRequest(t, "GET", legacyMailURL).AddTokenAuth(readToken), http.StatusOK)
	require.Equal(t, detail, DecodeJSON(t, legacyResp, map[string]any{}))
	MakeRequest(t, NewRequest(t, "GET", mailURL+"/attachments").AddTokenAuth(otherToken), http.StatusNotFound)
	MakeRequest(t, NewRequest(t, "GET", mailURL).AddTokenAuth(otherToken), http.StatusNotFound)

	status := map[string]string{"process_status": mail_model.ProcessProcessing}
	patch := func(token string, expected int) {
		MakeRequest(t, NewRequestWithJSON(t, "PATCH", mailURL+"/status", status).AddTokenAuth(token), expected)
	}
	patch(readToken, http.StatusForbidden)
	patch(otherToken, http.StatusNotFound)
	patch(token, http.StatusOK)
	patch(token, http.StatusOK)

	customer := &odm_model.Customer{CustomerCode: "MCP-TEST", CustomerName: "MCP Test", Status: "enabled"}
	requirementType := &odm_model.RequirementType{Name: "MCP Test Type", Status: "enabled"}
	followupType := &odm_model.RequirementFollowupType{Name: "MCP Test Followup", Status: "enabled"}
	require.NoError(t, db.Insert(ctx, customer, requirementType, followupType))
	body := map[string]any{
		"idempotency_key": "mail-create", "customer_id": customer.ID,
		"title": "MCP request", "requirement_type": requirementType.Name,
	}
	post := func(url, token string, body map[string]any, expected int) map[string]int64 {
		resp := MakeRequest(t, NewRequestWithJSON(t, "POST", url, body).AddTokenAuth(token), expected)
		if expected == http.StatusCreated || expected == http.StatusOK {
			return DecodeJSON(t, resp, map[string]int64{})
		}
		return nil
	}
	req := post(base+"/requirements", token, body, http.StatusCreated)
	require.Positive(t, req["id"])
	require.Equal(t, req, post(base+"/requirements", token, body, http.StatusOK))
	body["title"] = "Different request"
	post(base+"/requirements", token, body, http.StatusConflict)
	reqURL := fmt.Sprintf("%s/requirements/%d", base, req["id"])
	MakeRequest(t, NewRequest(t, "GET", reqURL).AddTokenAuth(otherToken), http.StatusNotFound)
	followup := map[string]any{
		"idempotency_key": "mail-followup", "followup_type_id": followupType.ID,
		"content": "Followed up", "status_after": odm_model.RequirementStatusActive,
	}
	post(reqURL+"/followups", otherToken, followup, http.StatusNotFound)
	post(reqURL+"/followups", token, followup, http.StatusCreated)
	post(reqURL+"/followups", token, followup, http.StatusOK)
	records, err := odm_model.ListRequirementFollowups(ctx, req["id"])
	require.NoError(t, err)
	require.Len(t, records, 1)
}
