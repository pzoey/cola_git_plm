// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	"gitea.dev/models/unittest"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/setting"
	"gitea.dev/modules/storage"
	"github.com/emersion/go-imap/backend/memory"
	"github.com/emersion/go-imap/server"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestMain(m *testing.M) { unittest.MainTest(m, &unittest.TestOptions{FixtureFiles: []string{}}) }

func mailEnv(t *testing.T) *mail_model.Account {
	t.Helper()
	require.NoError(t, unittest.PrepareTestDatabase())
	oldKey, oldStorage := setting.SecretKey, storage.Attachments
	t.Cleanup(func() { setting.SecretKey = oldKey; storage.Attachments = oldStorage })
	setting.SecretKey = "test-mail-secret"
	owner := &user_model.User{ID: 42, Name: "mail-owner", LowerName: "mail-owner", Email: "mail-owner@example.test", IsActive: true}
	if found, err := db.GetEngine(t.Context()).ID(owner.ID).Exist(new(user_model.User)); err != nil {
		require.NoError(t, err)
	} else if !found {
		_, err = db.GetEngine(t.Context()).Insert(owner)
		require.NoError(t, err)
	} else {
		_, err = db.GetEngine(t.Context()).ID(owner.ID).Cols("is_active", "prohibit_login").Update(owner)
		require.NoError(t, err)
	}

	store, err := storage.NewLocalStorage(t.Context(), &setting.Storage{Path: t.TempDir()})
	require.NoError(t, err)
	storage.Attachments = store
	a, err := SaveAccount(t.Context(), 42, AccountInput{Account: mail_model.Account{Name: "测试邮箱", Address: "sender@example.test", Provider: "custom", IMAPHost: "127.0.0.1", IMAPPort: 993, IMAPSecurity: "tls", IMAPUsername: "username", IMAPEnabled: true, SMTPHost: "127.0.0.1", SMTPPort: 465, SMTPSecurity: "tls", SMTPUsername: "username", SMTPEnabled: true, IntervalMinutes: 5}, IMAPPassword: "password", SMTPPassword: "smtp-password"})
	require.NoError(t, err)
	return a
}
func TestAccountEncryptionOwnershipAndEditing(t *testing.T) {
	a := mailEnv(t)
	ctx := t.Context()
	c, err := credentials(ctx, a)
	require.NoError(t, err)
	require.NotContains(t, c.IMAPCipher, "password")
	require.NotEqual(t, c.IMAPCipher, c.SMTPCipher)
	p, err := decryptCredential(c.IMAPCipher, 42, a.ID, "imap")
	require.NoError(t, err)
	require.Equal(t, "password", p)
	_, err = decryptCredential(c.IMAPCipher, 43, a.ID, "imap")
	require.Error(t, err)
	_, err = decryptCredential(c.IMAPCipher, 42, a.ID, "smtp")
	require.Error(t, err)
	_, err = Account(ctx, 43, a.ID)
	require.ErrorIs(t, err, ErrNotFound)
	input := AccountInput{Account: *a}
	input.Account.Name = "已修改"
	saved, err := SaveAccount(ctx, 42, input)
	require.NoError(t, err)
	after, err := credentials(ctx, saved)
	require.NoError(t, err)
	require.Equal(t, c.IMAPCipher, after.IMAPCipher)
	require.Equal(t, c.SMTPCipher, after.SMTPCipher)
	_, err = SaveAccount(ctx, 42, input)
	require.Error(t, err, "stale forms cannot overwrite settings")
	_, err = SaveAccount(ctx, 43, AccountInput{Account: *saved})
	require.ErrorIs(t, err, ErrNotFound)
	next := AccountInput{Account: *saved, SMTPPassword: "replacement"}
	_, err = SaveAccount(ctx, 42, next)
	require.NoError(t, err)
	latest, err := credentials(ctx, saved)
	require.NoError(t, err)
	require.Equal(t, c.IMAPCipher, latest.IMAPCipher)
	require.NotEqual(t, c.SMTPCipher, latest.SMTPCipher)
	latestA, err := Account(ctx, 42, a.ID)
	require.NoError(t, err)
	latestA.AutoReceive = true
	latestA.IMAPEnabled = false
	_, err = SaveAccount(ctx, 42, AccountInput{Account: *latestA})
	require.Error(t, err)
}
func TestParseChineseMultipartAndSafeHTML(t *testing.T) {
	a := mailEnv(t)
	m := &mail_model.Message{Subject: "客户打样需求", TextBody: "请打样，谢谢。", ToAddresses: "one@example.test, two@example.test", CcAddresses: "cc@example.test", MessageID: "<test@example.test>", CreatedAt: time.Now()}
	raw, err := buildMIME(a, m, []File{{Name: "规格说明.txt", MIMEType: "text/plain", Data: []byte("中文附件")}, {Name: "other.pdf", MIMEType: "application/pdf", Data: []byte("%PDF test")}})
	require.NoError(t, err)
	parsed, err := Parse(raw)
	require.NoError(t, err)
	require.Equal(t, m.Subject, parsed.Message.Subject)
	require.Contains(t, parsed.Message.TextBody, "请打样")
	require.Len(t, parsed.Files, 2)
	require.Equal(t, "规格说明.txt", parsed.Files[0].Name)
	require.Equal(t, []byte("中文附件"), parsed.Files[0].Data)
	require.Equal(t, m.CcAddresses, parsed.Message.CcAddresses)
	legacy := []byte("From: from@example.test\r\nSubject: =?GB18030?B?1tDOxA==?=\r\nContent-Type: text/plain; charset=gb18030\r\nContent-Transfer-Encoding: base64\r\n\r\n1tDOxA==\r\n")
	decoded, err := Parse(legacy)
	require.NoError(t, err)
	require.Equal(t, "中文", decoded.Message.Subject)
	require.Contains(t, decoded.Message.TextBody, "中文")
	inline := []byte("From: from@example.test\r\nContent-Type: multipart/related; boundary=parts\r\n\r\n--parts\r\nContent-Type: text/html; charset=utf-8\r\n\r\n<p>中文<img src=\"cid:picture\"></p>\r\n--parts\r\nContent-Type: image/png\r\nContent-Disposition: inline; filename=pic.png\r\nContent-ID: <picture>\r\nContent-Transfer-Encoding: base64\r\n\r\naW1hZ2U=\r\n--parts--\r\n")
	decoded, err = Parse(inline)
	require.NoError(t, err)
	require.Len(t, decoded.Files, 1)
	require.True(t, decoded.Files[0].Inline)
	require.Equal(t, "picture", decoded.Files[0].ContentID)
	html := `<script>alert(1)</script><p onclick="x()">正文</p><img src="https://tracker.test/a" srcset="//tracker.test/b 2x"><img src="cid:picture" onerror="x()"><iframe src="//evil.test"></iframe><svg onload="x()"></svg><a href="javascript:alert(1)">bad</a><form action="/user/settings"><input></form>`
	clean := string(SafeHTML(html, 100, []*mail_model.Attachment{{ID: 9, ContentID: "picture", IsInline: true, MIMEType: "image/png", Name: "图.png"}}))
	for _, forbidden := range []string{"<script", "onclick", "onerror", "tracker.test", "<iframe", "<svg", "javascript:", "<form", "srcset"} {
		require.NotContains(t, clean, forbidden)
	}
	require.Contains(t, clean, "/user/settings/mail/messages/100/attachments/9?inline=1")
	require.Contains(t, clean, "正文")
}
func TestPersistencePermissionsUniqueIndexAndLease(t *testing.T) {
	a := mailEnv(t)
	ctx := t.Context()
	m := &mail_model.Message{UserID: 42, AccountID: a.ID, UniqueKey: receiveKey(a, 9, 1), Direction: "in", Subject: "private", Status: "received"}
	require.NoError(t, persistMessage(ctx, m, []File{{Name: "a.txt", Data: []byte("a")}, {Name: "b.txt", Data: []byte("b")}}, []byte("raw")))
	files, err := Attachments(ctx, 42, m.ID)
	require.NoError(t, err)
	require.Len(t, files, 2)
	require.NotEqual(t, files[0].UUID, files[1].UUID)
	_, err = Message(ctx, 43, m.ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = Attachment(ctx, 43, m.ID, files[0].ID)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = Attachment(ctx, 42, m.ID+1, files[0].ID)
	require.Error(t, err)
	require.NoError(t, MarkRead(ctx, 42, m.ID, true))
	require.Error(t, MarkRead(ctx, 43, m.ID, false))
	rows, total, err := Messages(ctx, 42, ListOptions{Unread: true})
	require.NoError(t, err)
	require.Empty(t, rows)
	require.Zero(t, total)
	_, total, err = Messages(ctx, 43, ListOptions{})
	require.NoError(t, err)
	require.Zero(t, total)
	duplicate := *m
	duplicate.ID = 0
	require.Error(t, persistMessage(ctx, &duplicate, nil, []byte("duplicate")), "unique UID constraint is in the database")
	raw, err := storage.Attachments.Open(ObjectPath(m.RawUUID))
	require.NoError(t, err)
	data, err := io.ReadAll(raw)
	raw.Close()
	require.NoError(t, err)
	require.Equal(t, []byte("raw"), data)
	_, token, err := claimReceive(ctx, 42, a.ID, false)
	require.NoError(t, err)
	require.NotEmpty(t, token)
	_, _, err = claimReceive(ctx, 42, a.ID, false)
	require.ErrorIs(t, err, ErrBusy)
	_, err = SaveAccount(ctx, 42, AccountInput{Account: *a})
	require.ErrorIs(t, err, ErrBusy)
	_, err = db.GetEngine(ctx).ID(a.ID).Cols("receive_lease_until").Update(&mail_model.Account{ReceiveLeaseUntil: time.Now().Add(-time.Minute).Unix()})
	require.NoError(t, err)
	_, token2, err := claimReceive(ctx, 42, a.ID, false)
	require.NoError(t, err)
	require.NotEqual(t, token, token2, "expired work can recover after a process restart")
}
func TestSendIdempotencyFailuresAndRecovery(t *testing.T) {
	a := mailEnv(t)
	ctx := t.Context()
	var calls atomic.Int32
	delivery := func(_ context.Context, _ *mail_model.Account, _ []string, raw []byte) (bool, error) {
		calls.Add(1)
		require.Contains(t, string(raw), "Message-ID:")
		return false, nil
	}
	in := ComposeInput{AccountID: a.ID, Token: uuid.NewString(), To: "to@example.test", Subject: "测试发送", Body: "你好", Files: []File{{Name: "x.txt", Data: []byte("x")}}}
	sent, err := send(ctx, 42, in, delivery)
	require.NoError(t, err)
	require.Equal(t, "sent", sent.Status)
	require.Equal(t, mail_model.ProcessPending, sent.ProcessStatus)
	require.False(t, sent.SentAt.IsZero())
	repeated, err := send(ctx, 42, in, delivery)
	require.NoError(t, err)
	require.Equal(t, sent.ID, repeated.ID)
	require.EqualValues(t, 1, calls.Load())
	_, err = send(ctx, 43, in, delivery)
	require.ErrorIs(t, err, ErrNotFound)
	require.EqualValues(t, 1, calls.Load())
	for _, unknown := range []bool{false, true} {
		in.Token = uuid.NewString()
		m, err := send(ctx, 42, in, func(context.Context, *mail_model.Account, []string, []byte) (bool, error) {
			return unknown, errors.New("server echoed secret password")
		})
		require.NoError(t, err)
		if unknown {
			require.Equal(t, "unknown", m.Status)
		} else {
			require.Equal(t, "failed", m.Status)
		}
		require.NotContains(t, m.ErrorMessage, "password")
		require.True(t, m.SentAt.IsZero())
		_, err = send(ctx, 42, in, delivery)
		require.NoError(t, err)
		require.EqualValues(t, 1, calls.Load())
	}
	m := &mail_model.Message{UserID: 42, AccountID: a.ID, UniqueKey: "out:" + uuid.NewString(), Direction: "out", Status: "sending", UpdatedAt: time.Now().Add(-time.Hour)}
	_, err = db.GetEngine(ctx).NoAutoTime().Insert(m)
	require.NoError(t, err)
	require.NoError(t, RecoverInterruptedSends(ctx))
	m, err = Message(ctx, 42, m.ID)
	require.NoError(t, err)
	require.Equal(t, "unknown", m.Status)
	in.Token = uuid.NewString()
	in.Subject = "injection\r\nBcc: victim@example.test"
	_, err = send(ctx, 42, in, delivery)
	require.Error(t, err)
	require.EqualValues(t, 1, calls.Load())
}

func trustedTestTLS(t *testing.T) tls.Certificate {
	t.Helper()
	s := httptest.NewTLSServer(nil)
	cert := s.TLS.Certificates[0]
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	require.NoError(t, err)
	s.Close()
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	previous := tlsClientConfig
	tlsClientConfig = func(host string) *tls.Config {
		return &tls.Config{ServerName: host, RootCAs: roots, MinVersion: tls.VersionTLS12}
	}
	t.Cleanup(func() { tlsClientConfig = previous })
	return cert
}
func TestIMAPReceiveAndPersistedSchedule(t *testing.T) {
	a := mailEnv(t)
	ctx := t.Context()
	cert := trustedTestTLS(t)
	be := memory.New()
	user, err := be.Login(nil, "username", "password")
	require.NoError(t, err)
	box, err := user.GetMailbox("INBOX")
	require.NoError(t, err)
	mb := box.(*memory.Mailbox)
	mb.Messages = nil
	raw := []byte("From: sender@example.test\r\nTo: receiver@example.test\r\nSubject: =?UTF-8?B?5Lit5paH?=\r\nMessage-ID: <incoming@example.test>\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n客户需求\r\n")
	require.NoError(t, mb.CreateMessage(nil, time.Now(), bytes.NewReader(raw)))
	srv := server.New(be)
	srv.TLSConfig = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	listener, err := tls.Listen("tcp", "127.0.0.1:0", srv.TLSConfig)
	require.NoError(t, err)
	go func() { _ = srv.Serve(listener) }()
	t.Cleanup(func() { _ = srv.Close(); _ = listener.Close() })
	a.IMAPPort = listener.Addr().(*net.TCPAddr).Port
	a.AutoReceive = true
	a, err = SaveAccount(ctx, 42, AccountInput{Account: *a})
	require.NoError(t, err)
	require.NoError(t, TestIMAP(ctx, 42, a.ID))
	n, err := Receive(ctx, 42, a.ID)
	require.NoError(t, err)
	require.Equal(t, 1, n)
	n, err = Receive(ctx, 42, a.ID)
	require.NoError(t, err)
	require.Zero(t, n)
	rows, total, err := Messages(ctx, 42, ListOptions{})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Equal(t, "中文", rows[0].Subject)
	require.Equal(t, mail_model.ProcessPending, rows[0].ProcessStatus)
	require.Contains(t, rows[0].TextBody, "客户需求")
	// Resetting the persisted cursor simulates interruption before checkpointing.
	_, err = db.GetEngine(ctx).ID(a.ID).Cols("last_uid").Update(&mail_model.Account{LastUID: 0})
	require.NoError(t, err)
	n, err = Receive(ctx, 42, a.ID)
	require.NoError(t, err)
	require.Zero(t, n)
	require.NoError(t, mb.CreateMessage(nil, time.Now(), bytes.NewReader(raw)))
	_, err = db.GetEngine(ctx).ID(a.ID).Cols("next_receive_unix").Update(&mail_model.Account{NextReceiveUnix: 0})
	require.NoError(t, err)
	require.NoError(t, RunSchedule(ctx))
	_, total, err = Messages(ctx, 42, ListOptions{})
	require.NoError(t, err)
	require.EqualValues(t, 2, total, "distinct IMAP UIDs must remain distinct even with the same Message-ID")
	// STARTTLS is a mandatory upgrade, never a fallback to plaintext.
	plain, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	go func() { _ = srv.Serve(plain) }()
	t.Cleanup(func() { plain.Close() })
	latest, err := Account(ctx, 42, a.ID)
	require.NoError(t, err)
	latest.IMAPPort = plain.Addr().(*net.TCPAddr).Port
	latest.IMAPSecurity = "starttls"
	latest, err = SaveAccount(ctx, 42, AccountInput{Account: *latest})
	require.NoError(t, err)
	require.NoError(t, TestIMAP(ctx, 42, latest.ID))
}

func TestAttachmentRollback(t *testing.T) {
	a := mailEnv(t)
	ctx := t.Context()
	store := &failingStorage{ObjectStorage: storage.Attachments}
	storage.Attachments = store
	m := &mail_model.Message{UserID: 42, AccountID: a.ID, UniqueKey: "in:rollback", Direction: "in"}
	require.Error(t, persistMessage(ctx, m, []File{{Name: "x", Data: []byte("one")}, {Name: "y", Data: []byte("two")}}, []byte("raw")))
	count, err := db.GetEngine(ctx).Where("account_id = ?", a.ID).Count(new(mail_model.Message))
	require.NoError(t, err)
	require.Zero(t, count)
	for _, key := range store.keys {
		_, err = store.Stat(key)
		require.Error(t, err, "objects must be removed when metadata fails")
	}
}

type failingStorage struct {
	storage.ObjectStorage
	keys []string
}

func (s *failingStorage) Save(key string, r io.Reader, size int64) (int64, error) {
	s.keys = append(s.keys, key)
	if len(s.keys) == 3 {
		return 0, errors.New("storage failure")
	}
	return s.ObjectStorage.Save(key, r, size)
}

func TestCredentialsNeverInPublicData(t *testing.T) {
	a := mailEnv(t)
	root := setting.GetGiteaTestSourceRoot()
	for _, file := range []string{"mail_accounts.tmpl", "mail_list.tmpl", "mail_detail.tmpl", "mail_compose.tmpl"} {
		b, err := os.ReadFile(filepath.Join(root, "templates/user/settings", file))
		require.NoError(t, err)
		require.NotContains(t, string(b), "IMAPCipher")
		require.NotContains(t, string(b), "SMTPCipher")
		require.NotContains(t, string(b), "IMAPPassword")
	}
	rows, err := db.GetEngine(t.Context()).Query("SELECT * FROM odm_mail_account WHERE id = ?", a.ID)
	require.NoError(t, err)
	for key := range rows[0] {
		require.NotContains(t, strings.ToLower(key), "cipher")
		require.NotContains(t, strings.ToLower(key), "password")
	}
}
