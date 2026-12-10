// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package mail

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	"gitea.dev/modules/storage"
	"github.com/google/uuid"
)

type ComposeInput struct {
	AccountID                               int64
	Token, To, Cc, Subject, Body, InReplyTo string
	Files                                   []File
	ForwardMessageID, ReplyMessageID        int64
	DraftID, DraftRevision                  int64
	RemoveDraftFiles                        []int64
	RichText                                bool
}

func parseAddresses(value string, required bool) (string, []string, error) {
	if strings.ContainsAny(value, "\r\n\x00") {
		return "", nil, errors.New("收件人格式无效")
	}
	value = strings.TrimSpace(value)
	if value == "" && !required {
		return "", nil, nil
	}
	items, err := mail.ParseAddressList(value)
	if err != nil || len(items) == 0 || len(items) > 20 {
		return "", nil, errors.New("请输入有效的收件人邮箱，多个地址用逗号分隔，最多 20 个")
	}
	formatted := make([]string, 0, len(items))
	addresses := make([]string, 0, len(items))
	for _, a := range items {
		if strings.ContainsAny(a.Address, "\r\n\x00") || len(a.Address) > 254 || len(a.Name) > 300 || !strings.Contains(a.Address, "@") {
			return "", nil, errors.New("收件人无效")
		}
		formatted = append(formatted, a.String())
		addresses = append(addresses, a.Address)
	}
	return strings.Join(formatted, ", "), addresses, nil
}
func validateCompose(in ComposeInput) (string, string, []string, error) {
	if _, err := uuid.Parse(in.Token); err != nil {
		return "", "", nil, errors.New("发送令牌无效，请重新打开撰写页面")
	}
	if strings.TrimSpace(in.Subject) == "" || len(in.Subject) > 998 || strings.ContainsAny(in.Subject, "\r\n\x00") {
		return "", "", nil, errors.New("主题必填，不能包含换行，最多 998 字节")
	}
	if in.RichText && !RichTextEnabled() {
		return "", "", nil, errors.New("富文本未开放，请改用纯文本")
	}
	if len(in.Body) > 2<<20 {
		return "", "", nil, errors.New("正文超过 2 MiB")
	}
	if strings.ContainsAny(in.InReplyTo, "\r\n\x00") || len(in.InReplyTo) > 998 {
		return "", "", nil, errors.New("回复标识无效")
	}
	to, tos, err := parseAddresses(in.To, true)
	if err != nil {
		return "", "", nil, err
	}
	cc, ccs, err := parseAddresses(in.Cc, false)
	if err != nil {
		return "", "", nil, err
	}
	if len(tos)+len(ccs) > 20 {
		return "", "", nil, errors.New("单封邮件收件人及抄送合计最多 20 个")
	}
	if len(in.Files) > MaxAttachmentCount {
		return "", "", nil, errors.New("附件数量超限")
	}
	return to, cc, append(tos, ccs...), nil
}
func writeMailHeader(b *bytes.Buffer, name, value string) {
	line := name + ":"
	for _, word := range strings.Fields(value) {
		if len(line)+1+len(word) > 78 {
			b.WriteString(line + "\r\n")
			line = " " + word
		} else {
			line += " " + word
		}
	}
	b.WriteString(line + "\r\n")
}

func buildMIME(a *mail_model.Account, m *mail_model.Message, files []File) ([]byte, error) {
	var b bytes.Buffer
	from := (&mail.Address{Address: a.Address}).String()
	writeMailHeader(&b, "From", from)
	writeMailHeader(&b, "To", m.ToAddresses)
	if m.CcAddresses != "" {
		writeMailHeader(&b, "Cc", m.CcAddresses)
	}
	writeMailHeader(&b, "Subject", mime.QEncoding.Encode("UTF-8", m.Subject))
	fmt.Fprintf(&b, "Date: %s\r\nMessage-ID: %s\r\nMIME-Version: 1.0\r\n", m.CreatedAt.Format(time.RFC1123Z), m.MessageID)
	if parent := firstMessageID(m.InReplyTo); parent != "" {
		writeMailHeader(&b, "In-Reply-To", parent)
	}
	if refs := headerMessageIDs(m.ReferenceIDs); len(refs) > 0 {
		writeMailHeader(&b, "References", strings.Join(refs, " "))
	} else if parent := firstMessageID(m.InReplyTo); parent != "" {
		writeMailHeader(&b, "References", parent)
	}
	w := multipart.NewWriter(&b)
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=%q\r\n\r\n", w.Boundary())
	if m.HTMLBody == "" {
		if err := writeMailBody(w, "text/plain", m.TextBody); err != nil {
			return nil, err
		}
	} else {
		var alt bytes.Buffer
		alternative := multipart.NewWriter(&alt)
		if err := writeMailBody(alternative, "text/plain", m.TextBody); err != nil {
			return nil, err
		}
		if err := writeMailBody(alternative, "text/html", m.HTMLBody); err != nil {
			return nil, err
		}
		if err := alternative.Close(); err != nil {
			return nil, err
		}
		part, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": alternative.Boundary()})}})
		if err != nil {
			return nil, err
		}
		if _, err := alt.WriteTo(part); err != nil {
			return nil, err
		}
	}
	for _, f := range files {
		contentType, _, err := mime.ParseMediaType(f.MIMEType)
		if err != nil {
			contentType = "application/octet-stream"
		}
		name := safeFilename(f.Name)
		part, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {mime.FormatMediaType(contentType, map[string]string{"name": name})}, "Content-Disposition": {mime.FormatMediaType("attachment", map[string]string{"filename": name})}, "Content-Transfer-Encoding": {"base64"}})
		if err != nil {
			return nil, err
		}
		encoded := base64.StdEncoding.EncodeToString(f.Data)
		for len(encoded) > 0 {
			n := min(76, len(encoded))
			if _, err = io.WriteString(part, encoded[:n]+"\r\n"); err != nil {
				return nil, err
			}
			encoded = encoded[n:]
		}
		if b.Len() > MaxMessageBytes {
			return nil, errors.New("邮件及附件编码后超过 25 MiB")
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if b.Len() > MaxMessageBytes {
		return nil, errors.New("邮件及附件编码后超过 25 MiB")
	}
	return b.Bytes(), nil
}

func writeMailBody(w *multipart.Writer, contentType, body string) error {
	part, err := w.CreatePart(textproto.MIMEHeader{"Content-Type": {contentType + "; charset=UTF-8"}, "Content-Transfer-Encoding": {"quoted-printable"}})
	if err != nil {
		return err
	}
	qp := quotedprintable.NewWriter(part)
	if _, err := io.WriteString(qp, body); err != nil {
		return err
	}
	return qp.Close()
}

func connectSMTP(ctx context.Context, a *mail_model.Account) (*smtp.Client, func(), error) {
	ciphers, err := credentials(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	pass, err := decryptCredential(ciphers.SMTPCipher, a.UserID, a.ID, "smtp")
	if err != nil {
		return nil, nil, err
	}
	conn, err := dial(ctx, a.SMTPHost, a.SMTPPort, a.SMTPSecurity == "tls")
	if err != nil {
		return nil, nil, protocolError("smtp", "连接")
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	closeConn := func() { stop(); conn.Close() }
	c, err := smtp.NewClient(conn, a.SMTPHost)
	if err != nil {
		closeConn()
		return nil, nil, protocolError("smtp", "连接")
	}
	if a.SMTPSecurity == "starttls" {
		if err = c.StartTLS(tlsClientConfig(a.SMTPHost)); err != nil {
			closeConn()
			return nil, nil, protocolError("smtp", "STARTTLS")
		}
	}
	auth := smtp.Auth(smtp.PlainAuth("", a.SMTPUsername, pass, a.SMTPHost))
	if ok, mechanisms := c.Extension("AUTH"); !ok {
		closeConn()
		return nil, nil, protocolError("smtp", "认证")
	} else if !strings.Contains(strings.ToUpper(mechanisms), "PLAIN") && strings.Contains(strings.ToUpper(mechanisms), "LOGIN") {
		auth = &loginAuth{username: a.SMTPUsername, password: pass}
	}
	if err = c.Auth(auth); err != nil {
		closeConn()
		return nil, nil, protocolError("smtp", "认证")
	}
	return c, closeConn, nil
}

type loginAuth struct {
	username, password string
	step               int
}

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("SMTP 认证必须加密")
	}
	return "LOGIN", nil, nil
}
func (a *loginAuth) Next(_ []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	a.step++
	switch a.step {
	case 1:
		return []byte(a.username), nil
	case 2:
		return []byte(a.password), nil
	}
	return nil, errors.New("SMTP 认证步骤异常")
}
func TestSMTP(ctx context.Context, userID, id int64) error {
	a, err := Account(ctx, userID, id)
	if err != nil {
		return err
	}
	if !a.SMTPEnabled {
		return errors.New("请先启用 SMTP 并保存配置")
	}
	c, closeConn, err := connectSMTP(ctx, a)
	if err != nil {
		return err
	}
	defer closeConn()
	if err = c.Noop(); err != nil {
		return protocolError("smtp", "测试")
	}
	return nil
}

// smtpDelivery returns unknown=true after DATA begins, when it is unsafe to infer
// non-delivery from a broken connection. These messages are NEVER retried here.
func smtpDelivery(ctx context.Context, a *mail_model.Account, recipients []string, raw []byte) (unknown bool, err error) {
	c, closeConn, err := connectSMTP(ctx, a)
	if err != nil {
		return false, err
	}
	defer closeConn()
	if err = c.Mail(a.Address); err != nil {
		return false, protocolError("smtp", "设置发件人")
	}
	for _, r := range recipients {
		if err = c.Rcpt(r); err != nil {
			return false, protocolError("smtp", "设置收件人")
		}
	}
	w, err := c.Data()
	if err != nil {
		return false, protocolError("smtp", "开始发送")
	}
	if _, err = w.Write(raw); err != nil {
		return true, errors.New("邮件传输中断，发送结果待核实")
	}
	if err = w.Close(); err != nil {
		var response *textproto.Error
		if errors.As(err, &response) {
			return false, errors.New("SMTP 服务器拒绝接收邮件，请检查发送限制")
		}
		return true, errors.New("未收到 SMTP 接收确认，发送结果待核实")
	}
	// DATA acknowledgement is success. A subsequent QUIT failure cannot undo it.
	return false, nil
}

func Send(ctx context.Context, userID int64, in ComposeInput) (*mail_model.Message, error) {
	return send(ctx, userID, in, smtpDelivery)
}

type deliveryFunc func(context.Context, *mail_model.Account, []string, []byte) (bool, error)

func send(ctx context.Context, userID int64, in ComposeInput, deliver deliveryFunc) (*mail_model.Message, error) {
	a, err := Account(ctx, userID, in.AccountID)
	if err != nil {
		return nil, err
	}
	if !a.SMTPEnabled {
		return nil, errors.New("所选邮箱未启用 SMTP")
	}
	to, cc, recipients, err := validateCompose(in)
	if err != nil {
		return nil, err
	}
	key := "out:" + in.Token
	existing, err := messageByKey(ctx, userID, a.ID, key)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}
	files := append([]File(nil), in.Files...)
	var fileBytes int64
	for _, f := range files {
		fileBytes += int64(len(f.Data))
	}
	if fileBytes > MaxMessageBytes {
		return nil, errors.New("附件总大小超过 25 MiB")
	}
	if in.DraftID > 0 {
		saved, err := loadDraftFilesForSend(ctx, userID, in, MaxMessageBytes-fileBytes)
		if err != nil {
			return nil, err
		}
		for _, f := range saved {
			fileBytes += int64(len(f.Data))
		}
		files = append(files, saved...)
	}
	if in.ForwardMessageID > 0 {
		attachments, err := Attachments(ctx, userID, in.ForwardMessageID)
		if err != nil {
			return nil, err
		}
		for _, attachment := range attachments {
			if len(files) >= MaxAttachmentCount || attachment.Size < 0 || attachment.Size > MaxMessageBytes-fileBytes {
				return nil, errors.New("转发附件总大小或数量超限")
			}
			if storage.Attachments == nil {
				return nil, errors.New("附件存储不可用")
			}
			r, err := storage.Attachments.Open(ObjectPath(attachment.UUID))
			if err != nil {
				return nil, errors.New("读取转发附件失败")
			}
			data, readErr := readLimited(r, MaxMessageBytes-fileBytes)
			r.Close()
			if readErr != nil {
				return nil, readErr
			}
			fileBytes += int64(len(data))
			files = append(files, File{Name: attachment.Name, MIMEType: attachment.MIMEType, Data: data})
		}
	}
	if len(files) > MaxAttachmentCount {
		return nil, errors.New("附件数量超限")
	}
	var total int
	for _, f := range files {
		total += len(f.Data)
		if total > MaxMessageBytes {
			return nil, errors.New("附件总大小超过 25 MiB")
		}
	}
	now := time.Now()
	m := &mail_model.Message{UserID: userID, AccountID: a.ID, UniqueKey: key, Direction: "out", Status: "queued", IsRead: true, FromAddress: a.Address, ToAddresses: to, CcAddresses: cc, Subject: in.Subject, TextBody: in.Body, InReplyTo: in.InReplyTo, MessageID: "<" + uuid.NewString() + "@" + a.Address[strings.LastIndex(a.Address, "@")+1:] + ">", CreatedAt: now}
	if in.ReplyMessageID > 0 {
		source, err := Message(ctx, userID, in.ReplyMessageID)
		if err != nil {
			return nil, err
		}
		m.InReplyTo = firstMessageID(source.MessageID)
		m.ReferenceIDs = ReplyReferences(source)
	} else {
		m.InReplyTo = firstMessageID(in.InReplyTo)
		m.ReferenceIDs = m.InReplyTo
	}
	if in.RichText {
		m.HTMLBody, err = renderRichMail(in.Body)
		if err != nil {
			return nil, err
		}
	}
	raw, err := buildMIME(a, m, files)
	if err != nil {
		return nil, err
	}
	if err = persistMessage(ctx, m, files, raw); err != nil {
		existing, lookupErr := messageByKey(ctx, userID, a.ID, key)
		if lookupErr == nil && existing != nil {
			return existing, nil
		}
		return nil, errors.New("保存发件记录失败，邮件尚未发送")
	}
	// No send can occur before both MIME and the durable message exist.
	n, err := db.GetEngine(ctx).Where("id = ? AND user_id = ? AND status = ?", m.ID, userID, "queued").Cols("status").Update(&mail_model.Message{Status: "sending"})
	if err != nil {
		return m, errors.New("发件状态保存失败，邮件尚未发送")
	}
	if n != 1 {
		return Message(ctx, userID, m.ID)
	}
	m.Status = "sending"
	sendCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	unknown, sendErr := deliver(sendCtx, a, recipients, raw)
	if sendErr == nil {
		m.Status = "sent"
		m.SentAt = time.Now()
	} else if unknown {
		m.Status = "unknown"
		m.ErrorMessage = "发送结果待核实，请先向收件方确认，勿直接重复发送"
	} else {
		m.Status = "failed"
		m.ErrorMessage = "发送失败，请检查 SMTP 配置、授权码、收件地址和服务商限制"
	}
	done, cancelDone := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelDone()
	n, err = db.GetEngine(done).Where("id = ? AND user_id = ? AND status = ?", m.ID, userID, "sending").Cols("status", "sent_at", "error_message").Update(m)
	if err != nil || n != 1 {
		return m, errors.New("发送结果未能保存，请在已发送中核实状态后再操作")
	}
	// Failure is a durable result, not an HTTP retry instruction.
	return m, nil
}
