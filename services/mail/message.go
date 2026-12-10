// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT
package mail

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	audit_model "gitea.dev/models/audit"
	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	repo_model "gitea.dev/models/repo"
	"gitea.dev/modules/storage"
	"gitea.dev/services/audit"
	"github.com/google/uuid"
	"xorm.io/builder"
)

func Message(ctx context.Context, userID, id int64) (*mail_model.Message, error) {
	if userID <= 0 || id <= 0 {
		return nil, ErrNotFound
	}
	m := new(mail_model.Message)
	has, err := db.GetEngine(ctx).Where("id = ? AND user_id = ?", id, userID).Get(m)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, ErrNotFound
	}
	return m, nil
}
func Attachments(ctx context.Context, userID, messageID int64) ([]*mail_model.Attachment, error) {
	if _, err := Message(ctx, userID, messageID); err != nil {
		return nil, err
	}
	out := make([]*mail_model.Attachment, 0)
	err := db.GetEngine(ctx).Where("message_id = ?", messageID).Asc("id").Find(&out)
	return out, err
}
func Attachment(ctx context.Context, userID, messageID, id int64) (*mail_model.Attachment, error) {
	if _, err := Message(ctx, userID, messageID); err != nil {
		return nil, err
	}
	a := new(mail_model.Attachment)
	has, err := db.GetEngine(ctx).Where("id = ? AND message_id = ?", id, messageID).Get(a)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, ErrNotFound
	}
	return a, nil
}
func MarkRead(ctx context.Context, userID, id int64, read bool) error {
	if _, err := Message(ctx, userID, id); err != nil {
		return err
	}
	_, err := db.GetEngine(ctx).Where("id = ? AND user_id = ?", id, userID).Cols("is_read").Update(&mail_model.Message{IsRead: read})
	return err
}

var (
	ErrInvalidProcessStatus    = errors.New("邮件处理状态无效")
	ErrProcessStatusTransition = errors.New("当前邮件处理状态不支持此操作")
	ErrProcessStatusConflict   = errors.New("邮件处理状态已更新，请刷新后重试")
)

// ChangeProcessStatus is an explicit business operation, independent of reading,
// receiving and sending. Ownership is always derived from the authenticated user.
func ChangeProcessStatus(ctx context.Context, userID, id int64, status string) error {
	m, err := Message(ctx, userID, id)
	if err != nil {
		return err
	}
	if !mail_model.IsValidProcessStatus(status) {
		return ErrInvalidProcessStatus
	}
	if m.ProcessStatus == status {
		return nil
	}
	if !mail_model.CanChangeProcessStatus(m.ProcessStatus, status) {
		return ErrProcessStatusTransition
	}
	// Do not reset updated_at: interrupted SMTP detection uses that clock.
	// A conditional update prevents racing state changes from overwriting each other.
	affected, err := db.GetEngine(ctx).Where("id = ? AND user_id = ? AND process_status = ?", id, userID, m.ProcessStatus).
		NoAutoTime().Cols("process_status", "process_updated_at").
		Update(&mail_model.Message{ProcessStatus: status, ProcessUpdatedAt: time.Now()})
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrProcessStatusConflict
	}
	// Reuse the optional audit log; never copy message content or addresses to it.
	audit.Record(ctx, audit_model.UserMailProcessStatus, audit.ScopeFromUserID(ctx, userID),
		"message_id", id, "from_status", m.ProcessStatus, "to_status", status)
	return nil
}

type ListOptions struct {
	AccountID              int64
	Direction, Query       string
	ProcessStatus          string
	Unread, HasAttachments bool
	Page                   int
	// MailboxUserID is the mailbox browsed read-only by a superior (T33
	// ORG-05); 0 is the viewer's own mailbox. Only the web workspace URLs use
	// it; every query still takes the owner explicitly.
	MailboxUserID int64
}
type MessageRow struct {
	*mail_model.Message
	Summary string
}

func Messages(ctx context.Context, userID int64, opts ListOptions) ([]MessageRow, int64, error) {
	if userID <= 0 {
		return nil, 0, ErrNotFound
	}
	if opts.ProcessStatus != "" && !mail_model.IsValidProcessStatus(opts.ProcessStatus) {
		return nil, 0, ErrInvalidProcessStatus
	}
	opts.Direction = NormalizeFolder(opts.Direction)
	if opts.Page < 1 {
		opts.Page = 1
	}
	if opts.Page > 100000 {
		opts.Page = 100000
	}
	where := builder.And(builder.Eq{"user_id": userID}, folderFilter(opts.Direction))
	if opts.ProcessStatus != "" {
		where = where.And(builder.Eq{"process_status": opts.ProcessStatus})
	}
	if opts.AccountID > 0 {
		where = where.And(builder.Eq{"account_id": opts.AccountID})
	}
	if opts.Unread {
		where = where.And(builder.Eq{"is_read": false})
	}
	if opts.HasAttachments {
		where = where.And(builder.Eq{"has_attachments": true})
	}
	if q := strings.TrimSpace(opts.Query); q != "" {
		q = string([]rune(q)[:min(len([]rune(q)), 200)])
		where = where.And(builder.Or(builder.Like{"subject", q}, builder.Like{"from_address", q}, builder.Like{"to_addresses", q}, builder.Like{"text_body", q}))
	}
	count, err := db.GetEngine(ctx).Where(where).Count(new(mail_model.Message))
	if err != nil {
		return nil, 0, err
	}
	items := make([]*mail_model.Message, 0)
	err = db.GetEngine(ctx).Where(where).Omit("html_body", "raw_uuid").Desc("id").Limit(20, (opts.Page-1)*20).Find(&items)
	rows := make([]MessageRow, 0, len(items))
	for _, m := range items {
		rows = append(rows, MessageRow{Message: m, Summary: messageSummary(m.TextBody)})
	}
	return rows, count, err
}
func ObjectPath(id string) string { return repo_model.AttachmentRelativePath(id) }
func cleanupObjects(ids []string) {
	if storage.Attachments == nil {
		return
	}
	for _, id := range ids {
		_ = storage.Attachments.Delete(ObjectPath(id))
	}
}
func storeObject(data []byte, ids *[]string) (string, error) {
	if storage.Attachments == nil {
		return "", errors.New("附件存储尚未初始化")
	}
	id := uuid.NewString()
	*ids = append(*ids, id)
	n, err := storage.Attachments.Save(ObjectPath(id), bytes.NewReader(data), int64(len(data)))
	if err != nil || n != int64(len(data)) {
		return "", errors.New("保存邮件文件失败")
	}
	return id, nil
}

// Store the message and every attachment association in one transaction. Objects
// written before a rolled-back transaction are removed, including raw MIME.
func persistMessage(ctx context.Context, m *mail_model.Message, files []File, raw []byte) error {
	if m.ProcessStatus == "" {
		m.ProcessStatus = mail_model.ProcessPending
	}
	var objects []string
	err := db.WithTx(ctx, func(tx context.Context) error {
		if len(raw) > 0 {
			var err error
			m.RawUUID, err = storeObject(raw, &objects)
			if err != nil {
				return err
			}
		}
		m.HasAttachments = len(files) > 0
		if _, err := db.GetEngine(tx).Insert(m); err != nil {
			return err
		}
		for _, f := range files {
			id, err := storeObject(f.Data, &objects)
			if err != nil {
				return err
			}
			a := &mail_model.Attachment{MessageID: m.ID, Name: safeFilename(f.Name), MIMEType: f.MIMEType, Size: int64(len(f.Data)), UUID: id, ContentID: f.ContentID, IsInline: f.Inline}
			if _, err := db.GetEngine(tx).Insert(a); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		cleanupObjects(objects)
	}
	return err
}
func messageByKey(ctx context.Context, userID, accountID int64, key string) (*mail_model.Message, error) {
	m := new(mail_model.Message)
	has, err := db.GetEngine(ctx).Where("user_id = ? AND account_id = ? AND unique_key = ?", userID, accountID, key).Get(m)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, nil
	}
	return m, nil
}
func receiveKey(a *mail_model.Account, validity, uid int64) string {
	return fmt.Sprintf("in:%s:%d:%d", a.SyncKey, validity, uid)
}

// Never resend an interrupted SMTP attempt. The remote server may have accepted
// DATA even if this process crashed before recording its acknowledgement.
func RecoverInterruptedSends(ctx context.Context) error {
	_, err := db.GetEngine(ctx).Where("direction = ? AND status = ? AND updated_at < ?", "out", "sending", time.Now().Add(-10*time.Minute)).Cols("status", "error_message").Update(&mail_model.Message{Status: "unknown", ErrorMessage: "发送过程被中断，结果待核实；请先向收件方确认，勿直接重复发送"})
	return err
}
