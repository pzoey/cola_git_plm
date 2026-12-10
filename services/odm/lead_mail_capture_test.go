// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"bytes"
	"os"
	"testing"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	odm_model "gitea.dev/models/odm"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	mail_service "gitea.dev/services/mail"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestCaptureMailToLead(t *testing.T) {
	require.NoError(t, unittest.PrepareTestDatabase())
	ctx := t.Context()
	doer := &user_model.User{ID: 1, IsAdmin: true}
	old := storage.Attachments
	t.Cleanup(func() { storage.Attachments = old })
	local, err := storage.NewLocalStorage(ctx, &setting.Storage{Path: t.TempDir()})
	require.NoError(t, err)
	storage.Attachments = local

	customer := &odm_model.Customer{CustomerCode: "T324-C", CustomerName: "客户", OwnerID: doer.ID, IsApproved: true}
	require.NoError(t, db.Insert(ctx, customer))
	contact := &odm_model.CustomerContact{CustomerID: customer.ID, Email: "capture-t324@example.test", Name: "Contact"}
	require.NoError(t, db.Insert(ctx, contact))
	lead := &odm_model.Lead{LeadCode: "T324-L", CustomerID: customer.ID, OwnerID: doer.ID, Name: "线索", IsApproved: true}
	require.NoError(t, db.Insert(ctx, lead))
	account := &mail_model.Account{UserID: doer.ID, Name: "Email", Address: "local-t324@example.test", Provider: "custom", SyncKey: "t324"}
	require.NoError(t, db.Insert(ctx, account))
	raw := []byte("From: Contact <capture-t324@example.test>\r\nTo: local-t324@example.test\r\n" +
		"Subject: Samples\r\nMessage-ID: <sample-t324@example.test>\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n\r\n同意打样。付款方案待确认。\r\n")
	parsed, err := mail_service.Parse(raw)
	require.NoError(t, err)
	message := &parsed.Message
	message.UserID, message.AccountID, message.UniqueKey = doer.ID, account.ID, "t324-source"
	message.Direction, message.Status = "in", "received"
	other := &mail_model.Message{UserID: doer.ID, AccountID: account.ID, UniqueKey: "t324-other", Direction: "in", Status: "received"}
	require.NoError(t, db.Insert(ctx, message))
	require.NoError(t, db.Insert(ctx, other))
	file := &mail_model.Attachment{MessageID: message.ID, UUID: uuid.NewString(), Name: "报价.txt", Size: 3}
	skipped := &mail_model.Attachment{MessageID: message.ID, UUID: uuid.NewString(), Name: "不分享.txt", Size: 3}
	foreign := &mail_model.Attachment{MessageID: other.ID, UUID: uuid.NewString(), Name: "其他附件.txt", Size: 3}
	for _, a := range []*mail_model.Attachment{file, skipped, foreign} {
		require.NoError(t, db.Insert(ctx, a))
	}
	_, err = storage.Attachments.Save(mail_service.ObjectPath(file.UUID), bytes.NewBufferString("123"), 3)
	require.NoError(t, err)
	input := LeadMailCaptureInput{Content: "同意打样。", ContentKind: odm_model.LeadMailExcerpt, RequestToken: uuid.NewString(), AttachmentIDs: []int64{file.ID}}

	require.ErrorIs(t, CaptureMailToLead(ctx, doer, message.ID, lead.ID, input), ErrLeadCaptureDenied)
	require.ErrorIs(t, SetMailLeadLinks(ctx, doer, message.ID, []int64{lead.ID}, false), ErrMailContactRequired)
	require.NoError(t, ConfirmMailContact(ctx, doer, message.ID, contact.ID))
	require.NoError(t, SetMailLeadLinks(ctx, doer, message.ID, []int64{lead.ID}, false))
	require.ErrorIs(t, CaptureMailToLead(ctx, &user_model.User{ID: 2}, message.ID, lead.ID, input), mail_service.ErrNotFound)
	invalid := input
	invalid.AttachmentIDs = []int64{foreign.ID}
	require.ErrorIs(t, CaptureMailToLead(ctx, doer, message.ID, lead.ID, invalid), ErrLeadCaptureFiles)

	// The second attachment has no backing object. The first copy and both
	// database writes must be rolled back.
	failed := input
	failed.AttachmentIDs = []int64{file.ID, skipped.ID}
	require.Error(t, CaptureMailToLead(ctx, doer, message.ID, lead.ID, failed))
	objects := 0
	require.NoError(t, storage.Attachments.IterateObjects("", func(_ string, _ storage.Object) error {
		objects++
		return nil
	}))
	require.Equal(t, 1, objects, "only the original source object should remain")
	_, notesBefore, err := odm_model.ListLeadFollowups(ctx, lead.ID, 1, 10)
	require.NoError(t, err)
	require.Zero(t, notesBefore)

	require.NoError(t, CaptureMailToLead(ctx, doer, message.ID, lead.ID, input))
	require.NoError(t, CaptureMailToLead(ctx, doer, message.ID, lead.ID, input))
	require.ErrorIs(t, CaptureMailToLead(ctx, doer, message.ID, lead.ID, LeadMailCaptureInput{
		RequestToken: uuid.NewString(), AttachmentIDs: []int64{file.ID},
	}), ErrLeadCaptureExists)
	notes, notesCount, err := odm_model.ListLeadFollowups(ctx, lead.ID, 1, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, notesCount)
	require.Equal(t, input.Content, notes[0].Content)
	files, fileCount, err := odm_model.ListLeadAttachments(ctx, lead.ID, 1, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, fileCount)
	require.Equal(t, file.ID, files[0].SourceAttachmentID)
	require.NotEqual(t, file.UUID, files[0].UUID)

	trashed, err := mail_service.SetLocalMailView(ctx, doer.ID, message.ID, "trash")
	require.NoError(t, err)
	require.True(t, trashed.Trashed)
	require.Equal(t, message.MessageID, trashed.MessageID)
	require.Equal(t, message.TextBody, trashed.TextBody)
	require.NotNil(t, trashed.CustomerContactID)
	require.Equal(t, contact.ID, *trashed.CustomerContactID)
	links, err := GetMailBusinessContext(ctx, doer, trashed, false, true)
	require.NoError(t, err)
	require.Len(t, links.LeadLinks, 1)
	restored, err := mail_service.SetLocalMailView(ctx, doer.ID, message.ID, "restore")
	require.NoError(t, err)
	require.False(t, restored.Trashed)
	require.NoError(t, SetMailLeadLinks(ctx, doer, message.ID, []int64{lead.ID}, true))
	_, after, err := odm_model.ListLeadAttachments(ctx, lead.ID, 1, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, after)
	require.NoError(t, DeleteLead(ctx, doer, lead.ID))
	_, err = storage.Attachments.Stat(files[0].RelativePath())
	require.ErrorIs(t, err, os.ErrNotExist)
	_, err = storage.Attachments.Stat(mail_service.ObjectPath(file.UUID))
	require.NoError(t, err)
}
