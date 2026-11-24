// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package mail

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	mail_model "gitea.dev/models/mail"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"net"
	"net/textproto"
	"strings"
	"sync"
	"testing"
	"time"
)

// A real local TLS SMTP peer exercises authentication, STARTTLS, MIME transfer,
// rejection and lost acknowledgement without delivering any external messages.
func smtpPeer(t *testing.T, cert tls.Certificate, startTLS bool, mode string) (int, <-chan []byte) {
	t.Helper()
	base, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	config := &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	listener := net.Listener(base)
	if !startTLS {
		listener = tls.NewListener(base, config)
	}
	received := make(chan []byte, 10)
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		listener.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, c := range conns {
			c.Close()
		}
	})
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
			go func(conn net.Conn) {
				defer conn.Close()
				_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
				reader := bufio.NewReader(conn)
				secure := !startTLS
				write := func(s string) { _, _ = fmt.Fprint(conn, s) }
				write("220 localhost ESMTP\r\n")
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						return
					}
					line = strings.TrimSpace(line)
					command := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
					switch command {
					case "EHLO":
						if secure {
							write("250-localhost\r\n250 AUTH PLAIN LOGIN\r\n")
						} else {
							write("250-localhost\r\n250 STARTTLS\r\n")
						}
					case "HELO":
						write("250 localhost\r\n")
					case "STARTTLS":
						write("220 Ready to start TLS\r\n")
						tc := tls.Server(conn, config)
						if tc.Handshake() != nil {
							return
						}
						conn = tc
						reader = bufio.NewReader(conn)
						secure = true
					case "AUTH":
						if !secure {
							write("538 Encryption required\r\n")
							continue
						}
						parts := strings.Split(line, " ")
						if len(parts) != 3 {
							write("535 Invalid credentials\r\n")
							continue
						}
						decoded, _ := base64.StdEncoding.DecodeString(parts[2])
						if string(decoded) != "\x00username\x00smtp-password" {
							write("535 Invalid credentials\r\n")
						} else {
							write("235 Authenticated\r\n")
						}
					case "NOOP", "MAIL", "RSET":
						write("250 OK\r\n")
					case "RCPT":
						if mode == "reject-recipient" {
							write("550 Recipient rejected\r\n")
						} else {
							write("250 OK\r\n")
						}
					case "DATA":
						write("354 Send mail\r\n")
						data, err := textproto.NewReader(reader).ReadDotBytes()
						if err != nil {
							return
						}
						received <- data
						switch mode {
						case "drop-ack":
							return
						case "reject-data":
							write("552 Message rejected\r\n")
						default:
							write("250 Queued\r\n")
						}
					case "QUIT":
						write("221 Bye\r\n")
						return
					default:
						write("500 Unknown command\r\n")
					}
				}
			}(conn)
		}
	}()
	return base.Addr().(*net.TCPAddr).Port, received
}
func TestSMTPProtocolAndFailureStates(t *testing.T) {
	for _, tc := range []struct{ name, mode, security, status string }{{"tls-success", "", "tls", "sent"}, {"starttls-success", "", "starttls", "sent"}, {"recipient-rejection", "reject-recipient", "tls", "failed"}, {"data-rejection", "reject-data", "tls", "failed"}, {"lost-acknowledgement", "drop-ack", "tls", "unknown"}} {
		t.Run(tc.name, func(t *testing.T) {
			a := mailEnv(t)
			cert := trustedTestTLS(t)
			port, received := smtpPeer(t, cert, tc.security == "starttls", tc.mode)
			a.SMTPPort = port
			a.SMTPSecurity = tc.security
			var err error
			a, err = SaveAccount(t.Context(), 42, AccountInput{Account: *a})
			require.NoError(t, err)
			require.NoError(t, TestSMTP(t.Context(), 42, a.ID))
			in := ComposeInput{AccountID: a.ID, Token: uuid.NewString(), To: "recipient@example.test", Cc: "cc@example.test", Subject: "协议测试", Body: "真实 SMTP 传输", Files: []File{{Name: "中文.txt", MIMEType: "text/plain", Data: []byte("附件内容")}}}
			m, err := Send(t.Context(), 42, in)
			require.NoError(t, err)
			require.Equal(t, tc.status, m.Status)
			if tc.mode != "reject-recipient" {
				select {
				case raw := <-received:
					parsed, err := Parse(raw)
					require.NoError(t, err)
					require.Equal(t, in.Subject, parsed.Message.Subject)
					require.Len(t, parsed.Files, 1)
					require.Equal(t, []byte("附件内容"), parsed.Files[0].Data)
				case <-time.After(3 * time.Second):
					t.Fatal("SMTP server did not receive DATA")
				}
			}
			again, err := Send(t.Context(), 42, in)
			require.NoError(t, err)
			require.Equal(t, m.ID, again.ID)
			select {
			case <-received:
				t.Fatal("duplicate form must not retransmit DATA")
			default:
			}
		})
	}
}
func TestInterruptedDeliveryDoesNotReportSuccess(t *testing.T) {
	a := mailEnv(t)
	in := ComposeInput{AccountID: a.ID, Token: uuid.NewString(), To: "recipient@example.test", Subject: "cancel", Body: "test"}
	ctx, cancel := context.WithCancel(t.Context())
	m, err := send(ctx, 42, in, func(context.Context, *mail_model.Account, []string, []byte) (bool, error) {
		cancel()
		return true, context.Canceled
	})
	require.NoError(t, err)
	require.Equal(t, "unknown", m.Status)
	saved, err := Message(t.Context(), 42, m.ID)
	require.NoError(t, err)
	require.Equal(t, "unknown", saved.Status)
}
