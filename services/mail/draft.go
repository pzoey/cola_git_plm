// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package mail

import (
	"context"
	"errors"
	"slices"
	"strings"

	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	"gitea.dev/modules/storage"

	"github.com/google/uuid"
	"xorm.io/builder"
)

var ErrDraftConflict = errors.New("草稿已更新或已有发件记录，请重新打开后查看")

func Draft(ctx context.Context, userID, id int64) (*mail_model.Draft, error) {
	row := new(mail_model.Draft)
	ok, err := db.GetEngine(ctx).Where("id = ? AND user_id = ?", id, userID).Get(row)
	if err != nil {
		return nil, err
	}
	if !ok || id <= 0 || userID <= 0 {
		return nil, ErrNotFound
	}
	return row, nil
}

func Drafts(ctx context.Context, userID int64, opts ListOptions) ([]*mail_model.Draft, bool, error) {
	if userID <= 0 {
		return nil, false, ErrNotFound
	}
	var rows []*mail_model.Draft
	query := db.GetEngine(ctx).Where("user_id = ?", userID)
	if opts.AccountID > 0 {
		query = query.And("account_id = ?", opts.AccountID)
	}
	if opts.Query != "" {
		needle := "%" + mailLikeLiteral.Replace(opts.Query) + "%"
		query = query.And("(subject LIKE ? ESCAPE '!' OR to_addresses LIKE ? ESCAPE '!')", needle, needle)
	}
	err := query.Omit("body", "in_reply_to").Desc("updated_at", "id").Limit(21, (max(1, opts.Page)-1)*20).Find(&rows)
	return rows[:min(len(rows), 20)], len(rows) > 20, err
}

// LatestReplyDraft finds a saved reply for the owned source message.
func LatestReplyDraft(ctx context.Context, m *mail_model.Message) int64 {
	row := new(mail_model.Draft)
	ok, err := db.GetEngine(ctx).Where("user_id = ? AND account_id = ? AND reply_message_id = ?", m.UserID, m.AccountID, m.ID).
		Cols("id").Desc("updated_at", "id").Get(row)
	if err != nil || !ok {
		return 0
	}
	return row.ID
}

func DraftFiles(ctx context.Context, userID, id int64) ([]*mail_model.DraftFile, error) {
	if _, err := Draft(ctx, userID, id); err != nil {
		return nil, err
	}
	var files []*mail_model.DraftFile
	err := db.GetEngine(ctx).Where("draft_id = ?", id).Asc("id").Find(&files)
	return files, err
}

func ComposeFromDraft(d *mail_model.Draft) ComposeInput {
	return ComposeInput{DraftID: d.ID, DraftRevision: d.Revision, AccountID: d.AccountID, Token: d.Token,
		To: d.ToAddresses, Cc: d.CcAddresses, Subject: d.Subject, Body: d.Body, RichText: d.RichText,
		InReplyTo: d.InReplyTo, ReplyMessageID: d.ReplyMessageID, ForwardMessageID: d.ForwardMessageID}
}

func DraftSendRecord(ctx context.Context, d *mail_model.Draft) (*mail_model.Message, error) {
	return messageByKey(ctx, d.UserID, d.AccountID, "out:"+d.Token)
}

func SaveDraft(ctx context.Context, userID int64, in ComposeInput) (*mail_model.Draft, error) {
	if _, err := Account(ctx, userID, in.AccountID); err != nil {
		return nil, err
	}
	for _, source := range []int64{in.ReplyMessageID, in.ForwardMessageID} {
		if source > 0 {
			if _, err := Message(ctx, userID, source); err != nil {
				return nil, err
			}
		}
	}
	if len(in.To)+len(in.Cc) > 16000 || len(in.Subject) > 998 || len(in.Body) > 2<<20 ||
		len(in.InReplyTo) > 998 || strings.ContainsAny(in.Subject+in.InReplyTo, "\r\n\x00") || len(in.RemoveDraftFiles) > MaxAttachmentCount {
		return nil, errors.New("草稿正文、主题或地址超过限制")
	}
	if in.RichText && !RichTextEnabled() {
		return nil, errors.New("富文本未开放，请改用纯文本")
	}
	key, err := uuid.Parse(in.Token)
	if err != nil || key == uuid.Nil {
		return nil, ErrDraftConflict
	}
	d := &mail_model.Draft{ID: in.DraftID, UserID: userID, AccountID: in.AccountID, Token: key.String(),
		Revision: 1, ToAddresses: in.To, CcAddresses: in.Cc, Subject: in.Subject, Body: in.Body,
		RichText: in.RichText, InReplyTo: in.InReplyTo, ReplyMessageID: in.ReplyMessageID, ForwardMessageID: in.ForwardMessageID}
	var added, removed []string
	err = db.WithTx(ctx, func(tx context.Context) error {
		engine := db.GetEngine(tx)
		if d.ID > 0 {
			old, err := Draft(tx, userID, d.ID)
			if err != nil {
				return err
			}
			if old.Token != d.Token || old.Revision != in.DraftRevision {
				return ErrDraftConflict
			}
			// Keep the account bound once a draft has been saved, so the
			// account-scoped SMTP token cannot be reused from another mailbox.
			if d.AccountID != old.AccountID {
				return ErrDraftConflict
			}
			n, err := engine.Where("id = ? AND user_id = ? AND revision = ?", d.ID, userID, old.Revision).
				Cols("revision", "to_addresses", "cc_addresses", "subject", "body", "rich_text", "in_reply_to", "reply_message_id", "forward_message_id").
				Update(&mail_model.Draft{Revision: old.Revision + 1, ToAddresses: d.ToAddresses, CcAddresses: d.CcAddresses,
					Subject: d.Subject, Body: d.Body, RichText: d.RichText, InReplyTo: d.InReplyTo,
					ReplyMessageID: d.ReplyMessageID, ForwardMessageID: d.ForwardMessageID})
			if err != nil {
				return err
			}
			if n != 1 {
				return ErrDraftConflict
			}
			d.Revision = old.Revision + 1
		} else if _, err := engine.Insert(d); err != nil {
			return err
		}
		if delivery, err := DraftSendRecord(tx, d); err != nil {
			return err
		} else if delivery != nil {
			return ErrDraftConflict
		}
		files, err := DraftFiles(tx, userID, d.ID)
		if err != nil {
			return err
		}
		count, size := len(in.Files), int64(0)
		for i := range in.Files {
			size += int64(len(in.Files[i].Data))
		}
		for _, f := range files {
			if slices.Contains(in.RemoveDraftFiles, f.ID) {
				if _, err := engine.ID(f.ID).Delete(new(mail_model.DraftFile)); err != nil {
					return err
				}
				removed = append(removed, f.UUID)
				continue
			}
			count++
			size += f.Size
		}
		if count > MaxAttachmentCount || size > MaxMessageBytes {
			return errors.New("草稿附件大小或数量超过限制")
		}
		for _, f := range in.Files {
			id, err := storeObject(f.Data, &added)
			if err != nil {
				return err
			}
			if _, err := engine.Insert(&mail_model.DraftFile{DraftID: d.ID, UUID: id, Name: safeFilename(f.Name), MIMEType: f.MIMEType, Size: int64(len(f.Data))}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		cleanupObjects(added)
		return nil, err
	}
	cleanupObjects(removed)
	return d, nil
}

func DiscardDraft(ctx context.Context, userID, id, revision int64) error {
	var removed []string
	err := db.WithTx(ctx, func(tx context.Context) error {
		files, err := DraftFiles(tx, userID, id)
		if err != nil {
			return err
		}
		engine := db.GetEngine(tx)
		n, err := engine.Where("id = ? AND user_id = ? AND revision = ?", id, userID, revision).Delete(new(mail_model.Draft))
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrDraftConflict
		}
		if _, err := engine.Where(builder.Eq{"draft_id": id}).Delete(new(mail_model.DraftFile)); err != nil {
			return err
		}
		for _, f := range files {
			removed = append(removed, f.UUID)
		}
		return nil
	})
	if err == nil {
		cleanupObjects(removed)
	}
	return err
}

func loadDraftFilesForSend(ctx context.Context, userID int64, in ComposeInput, budget int64) ([]File, error) {
	d, err := Draft(ctx, userID, in.DraftID)
	if err != nil {
		return nil, err
	}
	if d.Token != in.Token || d.AccountID != in.AccountID || d.Revision != in.DraftRevision {
		return nil, ErrDraftConflict
	}
	files, err := DraftFiles(ctx, userID, d.ID)
	if err != nil {
		return nil, err
	}
	if len(files) > 0 && storage.Attachments == nil {
		return nil, errors.New("附件存储不可用")
	}
	out := make([]File, 0, len(files))
	for _, f := range files {
		if slices.Contains(in.RemoveDraftFiles, f.ID) {
			continue
		}
		if f.Size < 0 || f.Size > budget || len(out)+len(in.Files) >= MaxAttachmentCount {
			return nil, errors.New("草稿附件大小或数量超过限制")
		}
		r, err := storage.Attachments.Open(ObjectPath(f.UUID))
		if err != nil {
			return nil, err
		}
		content, err := readLimited(r, budget)
		r.Close()
		if err != nil {
			return nil, err
		}
		budget -= int64(len(content))
		out = append(out, File{Name: f.Name, MIMEType: f.MIMEType, Data: content})
	}
	current, err := Draft(ctx, userID, d.ID)
	if err != nil {
		return nil, err
	}
	if current.Revision != d.Revision {
		return nil, ErrDraftConflict
	}
	return out, nil
}
