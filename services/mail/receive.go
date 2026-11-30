// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package mail

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"sort"
	"time"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	user_model "gitea.dev/models/user"
	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	"github.com/google/uuid"
)

var tlsClientConfig = func(host string) *tls.Config { return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12} }

// All connections have a wall-clock deadline and are closed on cancellation,
// including while waiting for the greeting, TLS handshake or authentication.
func dial(ctx context.Context, host string, port int, implicitTLS bool) (net.Conn, error) {
	d := net.Dialer{Timeout: 15 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", address(host, port))
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(2 * time.Minute)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	_ = conn.SetDeadline(deadline)
	if implicitTLS {
		tc := tls.Client(conn, tlsClientConfig(host))
		if err := tc.HandshakeContext(ctx); err != nil {
			conn.Close()
			return nil, err
		}
		conn = tc
	}
	return conn, nil
}
func connectIMAP(ctx context.Context, a *mail_model.Account) (*client.Client, func(), error) {
	ciphers, err := credentials(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	pass, err := decryptCredential(ciphers.IMAPCipher, a.UserID, a.ID, "imap")
	if err != nil {
		return nil, nil, err
	}
	conn, err := dial(ctx, a.IMAPHost, a.IMAPPort, a.IMAPSecurity == "tls")
	if err != nil {
		return nil, nil, protocolError("imap", "连接")
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	closeConn := func() { stop(); conn.Close() }
	c, err := client.New(conn)
	if err != nil {
		closeConn()
		return nil, nil, protocolError("imap", "连接")
	}
	if a.IMAPSecurity == "starttls" {
		if err = c.StartTLS(tlsClientConfig(a.IMAPHost)); err != nil {
			closeConn()
			return nil, nil, protocolError("imap", "STARTTLS")
		}
	}
	if err = c.Login(a.IMAPUsername, pass); err != nil {
		closeConn()
		return nil, nil, protocolError("imap", "认证")
	}
	// Log out before closing so the client's reader sees the logout state and
	// does not print "use of closed network connection" after every receive.
	logoutAndClose := func() {
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		_ = c.Logout()
		closeConn()
	}
	return c, logoutAndClose, nil
}
func TestIMAP(ctx context.Context, userID, id int64) error {
	a, err := Account(ctx, userID, id)
	if err != nil {
		return err
	}
	if !a.IMAPEnabled {
		return errors.New("请先启用 IMAP 并保存配置")
	}
	c, closeConn, err := connectIMAP(ctx, a)
	if err != nil {
		return err
	}
	defer closeConn()
	if _, err = c.Select("INBOX", true); err != nil {
		return protocolError("imap", "打开收件箱")
	}
	return nil
}

func claimReceive(ctx context.Context, userID, id int64, automatic bool) (*mail_model.Account, string, error) {
	a, err := Account(ctx, userID, id)
	if err != nil {
		return nil, "", err
	}
	if !a.IMAPEnabled {
		return nil, "", errors.New("邮箱未启用 IMAP")
	}
	now := time.Now().Unix()
	token := uuid.NewString()
	q := db.GetEngine(ctx).Where("id = ? AND user_id = ? AND revision = ? AND receive_lease_until <= ?", id, userID, a.Revision, now)
	if automatic {
		q = q.And("auto_receive = ? AND next_receive_unix <= ?", true, now)
	}
	n, err := q.Cols("receive_lease_until", "receive_lease_token").Update(&mail_model.Account{ReceiveLeaseUntil: now + 300, ReceiveLeaseToken: token})
	if err != nil {
		return nil, "", err
	}
	if n != 1 {
		return nil, "", ErrBusy
	}
	return a, token, nil
}
func Receive(ctx context.Context, userID, id int64) (int, error) {
	return receive(ctx, userID, id, false)
}
func receive(ctx context.Context, userID, id int64, automatic bool) (count int, retErr error) {
	a, token, err := claimReceive(ctx, userID, id, automatic)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	defer func() {
		// Release even after HTTP cancellation. Token fencing prevents a stale worker
		// from modifying a lease owned by another process after expiration.
		done, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		result := fmt.Sprintf("收取完成：新增 %d 封", count)
		if retErr != nil {
			result = fmt.Sprintf("收取失败，已保存 %d 封；下次将重试。请检查连接或邮件大小", count)
		}
		n, err := db.GetEngine(done).Where("id = ? AND user_id = ? AND receive_lease_token = ?", id, userID, token).Cols("last_receive_unix", "last_result", "next_receive_unix", "receive_lease_until", "receive_lease_token").Update(&mail_model.Account{LastReceiveUnix: time.Now().Unix(), LastResult: result, NextReceiveUnix: time.Now().Add(time.Duration(a.IntervalMinutes) * time.Minute).Unix()})
		if (err != nil || n != 1) && retErr == nil {
			retErr = errors.New("保存收件结果失败")
		}
	}()
	c, closeConn, err := connectIMAP(ctx, a)
	if err != nil {
		return 0, err
	}
	defer closeConn()
	box, err := c.Select("INBOX", true)
	if err != nil {
		return 0, protocolError("imap", "打开收件箱")
	}
	validity := int64(box.UidValidity)
	if validity == 0 {
		return 0, errors.New("IMAP 服务器未返回有效 UIDVALIDITY")
	}
	lastUID := a.LastUID
	if validity != a.UIDValidity {
		lastUID = 0
	}
	// UIDNext is an exclusive upper bound. Never search n:* with n above the
	// maximum UID, because IMAP ranges are reversible and would refetch old mail.
	if box.UidNext == 0 {
		return 0, errors.New("IMAP 服务器未返回 UIDNEXT")
	}
	if lastUID >= int64(box.UidNext)-1 {
		return 0, nil
	}
	criteria := imap.NewSearchCriteria()
	criteria.Uid = new(imap.SeqSet)
	criteria.Uid.AddRange(uint32(lastUID+1), box.UidNext-1)
	uids, err := c.UidSearch(criteria)
	if err != nil {
		return 0, protocolError("imap", "查询邮件")
	}
	sort.Slice(uids, func(i, j int) bool { return uids[i] < uids[j] })
	// Catch up in bounded batches; next scheduled/manual run resumes the cursor.
	if len(uids) > 50 {
		uids = uids[:50]
	}
	for _, uid := range uids {
		if ctx.Err() != nil {
			return count, errors.New("收件超时或已取消")
		}
		key := receiveKey(a, validity, int64(uid))
		existing, err := messageByKey(ctx, userID, id, key)
		if err != nil {
			return count, err
		}
		if existing == nil {
			m, raw, err := fetchOne(c, uid)
			if err != nil {
				return count, err
			}
			if m == nil {
				continue
			} // Expunged between SEARCH and FETCH.
			parsed, err := Parse(raw)
			if err != nil {
				return count, err
			}
			msg := &parsed.Message
			msg.UserID = userID
			msg.AccountID = id
			msg.UniqueKey = key
			msg.UIDValidity = validity
			msg.UID = int64(uid)
			msg.ReceivedAt = m.InternalDate
			msg.Direction = "in"
			msg.Status = "received"
			if msg.ReceivedAt.IsZero() {
				msg.ReceivedAt = time.Now()
			}
			for _, flag := range m.Flags {
				if flag == imap.SeenFlag {
					msg.IsRead = true
				}
			}
			if err := persistMessage(ctx, msg, parsed.Files, raw); err != nil {
				// The unique index is the final defense across processes and retries.
				exists, lookupErr := messageByKey(ctx, userID, id, key)
				if lookupErr != nil || exists == nil {
					return count, errors.New("保存邮件失败，将在下次收件重试")
				}
			} else {
				count++
			}
		}
		n, err := db.GetEngine(ctx).Where("id = ? AND user_id = ? AND receive_lease_token = ? AND receive_lease_until > ?", id, userID, token, time.Now().Unix()).Cols("uid_validity", "last_uid").Update(&mail_model.Account{UIDValidity: validity, LastUID: int64(uid)})
		if err != nil {
			return count, err
		}
		if n != 1 {
			return count, ErrBusy
		}
	}
	return count, nil
}
func fetchOne(c *client.Client, uid uint32) (*imap.Message, []byte, error) {
	seq := new(imap.SeqSet)
	seq.AddNum(uid)
	// Inspect size before requesting the body; no unbounded message allocations.
	meta := make(chan *imap.Message, 1)
	err := c.UidFetch(seq, []imap.FetchItem{imap.FetchUid, imap.FetchRFC822Size, imap.FetchInternalDate, imap.FetchFlags}, meta)
	if err != nil {
		return nil, nil, protocolError("imap", "读取邮件信息")
	}
	m := <-meta
	if m == nil {
		return nil, nil, nil
	}
	if m.Size > MaxMessageBytes {
		return nil, nil, errors.New("邮件超过 25 MiB，暂未收取；请先移出收件箱后重试")
	}
	section := &imap.BodySectionName{Peek: true}
	messages := make(chan *imap.Message, 1)
	done := make(chan error, 1)
	go func() { done <- c.UidFetch(seq, []imap.FetchItem{imap.FetchUid, section.FetchItem()}, messages) }()
	var raw []byte
	var readErr error
	for body := range messages {
		if body.Uid == uid {
			r := body.GetBody(section)
			if r != nil {
				raw, readErr = readLimited(r, MaxMessageBytes)
			}
		}
	}
	err = <-done
	if err != nil {
		return nil, nil, protocolError("imap", "读取邮件正文")
	}
	if readErr != nil {
		return nil, nil, readErr
	}
	if raw == nil {
		return nil, nil, errors.New("IMAP 未返回邮件正文")
	}
	return m, raw, nil
}

// A fixed cron tick reads persisted due times. No browser or volatile per-user
// timer is involved. At most four mailboxes are connected in one process.
func RunSchedule(ctx context.Context) error {
	if err := RecoverInterruptedSends(ctx); err != nil {
		return err
	}
	accounts := make([]*mail_model.Account, 0)
	now := time.Now().Unix()
	err := db.GetEngine(ctx).Where("imap_enabled = ? AND auto_receive = ? AND next_receive_unix <= ? AND receive_lease_until <= ?", true, true, now, now).Asc("next_receive_unix", "id").Limit(100).Find(&accounts)
	if err != nil {
		return err
	}
	jobs := make(chan *mail_model.Account)
	done := make(chan struct{}, 4)
	for range 4 {
		go func() {
			defer func() { done <- struct{}{} }()
			for a := range jobs {
				if ctx.Err() == nil {
					owner, err := user_model.GetUserByID(ctx, a.UserID)
					if err == nil && owner.IsActive && !owner.ProhibitLogin {
						_, _ = receive(ctx, a.UserID, a.ID, true)
					}
				}
			}
		}()
	}
	for _, a := range accounts {
		select {
		case jobs <- a:
		case <-ctx.Done():
			close(jobs)
			for range 4 {
				<-done
			}
			return ctx.Err()
		}
	}
	close(jobs)
	for range 4 {
		<-done
	}
	return nil
}
