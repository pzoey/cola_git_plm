// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"testing"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	mail_service "gitea.dev/services/mail"

	"github.com/stretchr/testify/require"
)

func TestMailContactAndLeadLinks(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	doer := &user_model.User{ID: 1, IsAdmin: true}
	a := &mail_model.Account{UserID: 1, Name: "Mail", Address: "local-t323@example.test", Provider: "custom", SyncKey: "mail-contacts-t323"}
	_, err := db.GetEngine(ctx).Insert(a)
	require.NoError(t, err)

	customer := &odm_model.Customer{CustomerCode: "T323-A", CustomerName: "客户 A", OwnerID: 1, IsApproved: true}
	other := &odm_model.Customer{CustomerCode: "T323-B", CustomerName: "客户 B", OwnerID: 1, IsApproved: true}
	for _, c := range []*odm_model.Customer{customer, other} {
		_, err := db.GetEngine(ctx).Insert(c)
		require.NoError(t, err)
	}
	contact := &odm_model.CustomerContact{CustomerID: customer.ID, Name: "Contact", Email: "contact-t323@example.test"}
	_, err = db.GetEngine(ctx).Insert(contact)
	require.NoError(t, err)
	message := &mail_model.Message{UserID: a.UserID, AccountID: a.ID, UniqueKey: "mail-test-t323", FromAddress: "Contact <CONTACT-T323@example.test>", Direction: "in", Status: "received"}
	_, err = db.GetEngine(ctx).Insert(message)
	require.NoError(t, err)
	lead := &odm_model.Lead{OwnerID: 1, LeadCode: "T323-LA", Name: "Lead A", CustomerID: customer.ID, IsApproved: true}
	foreign := &odm_model.Lead{OwnerID: 1, LeadCode: "T323-LB", Name: "Lead B", CustomerID: other.ID, IsApproved: true}
	for _, l := range []*odm_model.Lead{lead, foreign} {
		_, err := db.GetEngine(ctx).Insert(l)
		require.NoError(t, err)
	}

	_, err = db.GetEngine(ctx).Insert(&odm_model.CustomerContact{CustomerID: other.ID, Name: "Duplicate", Email: contact.Email})
	require.Error(t, err, "the same email may not be stored for a different customer")
	require.ErrorIs(t, SetMailLeadLinks(ctx, doer, message.ID, []int64{lead.ID}, false), ErrMailContactRequired)
	require.ErrorIs(t, ConfirmMailContact(ctx, doer, message.ID, contact.ID+1), ErrMailContactUnavailable)
	require.ErrorIs(t, ConfirmMailContact(ctx, &user_model.User{ID: 2}, message.ID, contact.ID), mail_service.ErrNotFound)
	require.NoError(t, ConfirmMailContact(ctx, doer, message.ID, contact.ID))
	require.NoError(t, ConfirmMailContact(ctx, doer, message.ID, contact.ID))
	require.NoError(t, SetMailLeadLinks(ctx, doer, message.ID, []int64{lead.ID}, false))
	require.NoError(t, SetMailLeadLinks(ctx, doer, message.ID, []int64{lead.ID}, false))
	require.ErrorIs(t, SetMailLeadLinks(ctx, doer, message.ID, []int64{lead.ID, foreign.ID}, false), ErrMailLeadSelection)

	saved, err := mail_service.Message(ctx, doer.ID, message.ID)
	require.NoError(t, err)
	require.NotNil(t, saved.CustomerContactID)
	require.Equal(t, contact.ID, *saved.CustomerContactID)
	require.Equal(t, doer.ID, saved.ContactConfirmedBy)
	view, err := GetMailBusinessContext(ctx, doer, saved, false, true)
	require.NoError(t, err)
	require.Len(t, view.LeadLinks, 1)
	require.Equal(t, lead.ID, view.LeadLinks[0].ID)
	require.NoError(t, SetMailLeadLinks(ctx, doer, message.ID, []int64{lead.ID}, true))
	saved, err = mail_service.Message(ctx, doer.ID, message.ID)
	require.NoError(t, err)
	require.NotNil(t, saved.CustomerContactID)
	require.Equal(t, contact.ID, *saved.CustomerContactID)
}
