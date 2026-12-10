// Copyright 2026 The Gitea Authors. All rights reserved.
// SPDX-License-Identifier: MIT

package odm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	audit_model "gitea.dev/models/audit"
	"gitea.dev/models/db"
	mail_model "gitea.dev/models/mail"
	odm_model "gitea.dev/models/odm"
	user_model "gitea.dev/models/user"
	"gitea.dev/modules/log"
	"gitea.dev/modules/storage"
	"gitea.dev/services/audit"
	mail_service "gitea.dev/services/mail"

	"github.com/google/uuid"
)

var (
	ErrLeadCaptureDenied = errors.New("请先关联线索，并确认你有权添加跟进记录")
	ErrLeadCaptureEmpty  = errors.New("请填写要归入的文字或勾选附件")
	ErrLeadCaptureText   = errors.New("请核对文字和类型。原文摘录须保留原文，编辑后可选「整理说明」")
	ErrLeadCaptureFiles  = errors.New("只能选取这封邮件中的附件，单次附件不超过 25 MiB")
	ErrLeadCaptureExists = errors.New("所选附件已归入这条线索，不必重复保存")
	ErrLeadCaptureToken  = errors.New("表单已失效，请重新打开「归入线索」")
)

const LeadMailCaptureMaxRunes = 8000

type LeadMailCaptureInput struct {
	Content        string
	ContentKind    string
	AttachmentIDs  []int64
	RequestToken   string
	AIPreviewToken string
}

func captureMailTarget(ctx context.Context, doer *user_model.User, messageID, leadID int64) (*mail_model.Message, *odm_model.Lead, error) {
	if doer == nil || doer.ID <= 0 {
		return nil, nil, mail_service.ErrNotFound
	}
	message, err := mail_service.Message(ctx, doer.ID, messageID)
	if err != nil {
		return nil, nil, err
	}
	contact, err := mailMatchedContact(ctx, message)
	if err != nil {
		return nil, nil, err
	}
	if contact == nil {
		return nil, nil, ErrLeadCaptureDenied
	}
	lead, err := GetReadableLead(ctx, doer, leadID)
	if err != nil || lead.CustomerID != contact.CustomerID {
		return nil, nil, ErrLeadCaptureDenied
	}
	linked, err := db.GetEngine(ctx).Where("message_id = ? AND lead_id = ?", messageID, leadID).Exist(new(mail_model.LeadLink))
	if err != nil {
		return nil, nil, err
	}
	allowed, err := CanAddLeadFollowup(ctx, doer, lead)
	if err != nil {
		return nil, nil, err
	}
	if !linked || !allowed || EnsureBusinessWritable(ctx, "lead", leadID) != nil {
		return nil, nil, ErrLeadCaptureDenied
	}
	return message, lead, nil
}

func LeadMailCaptureOptions(ctx context.Context, doer *user_model.User, messageID, leadID int64) (*odm_model.Lead, []*mail_model.Attachment, error) {
	_, lead, err := captureMailTarget(ctx, doer, messageID, leadID)
	if err != nil {
		return nil, nil, err
	}
	files, err := mail_service.Attachments(ctx, doer.ID, messageID)
	if err != nil || len(files) == 0 {
		return lead, files, err
	}
	var already []*odm_model.LeadAttachment
	if err := db.GetEngine(ctx).Where("lead_id = ? AND mail_source_id IN (SELECT id FROM odm_lead_mail_source WHERE message_id = ?)", lead.ID, messageID).
		Cols("source_attachment_id").Find(&already); err != nil {
		return nil, nil, err
	}
	saved := make(map[int64]bool, len(already))
	for _, item := range already {
		saved[item.SourceAttachmentID] = true
	}
	remaining := make([]*mail_model.Attachment, 0, len(files))
	for _, file := range files {
		if !saved[file.ID] {
			remaining = append(remaining, file)
		}
	}
	return lead, remaining, nil
}

func captureSelectedFiles(ctx context.Context, doer *user_model.User, messageID, leadID int64, ids []int64) ([]*mail_model.Attachment, error) {
	selected := make([]*mail_model.Attachment, 0, len(ids))
	var total int64
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return nil, ErrLeadCaptureFiles
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		file, err := mail_service.Attachment(ctx, doer.ID, messageID, id)
		if errors.Is(err, mail_service.ErrNotFound) {
			return nil, ErrLeadCaptureFiles
		}
		if err != nil {
			return nil, err
		}
		exists, err := db.GetEngine(ctx).Where("lead_id = ? AND source_attachment_id = ?", leadID, id).Exist(new(odm_model.LeadAttachment))
		if err != nil {
			return nil, err
		}
		if !exists {
			if file.Size < 0 || file.Size > mail_service.MaxMessageBytes-total {
				return nil, ErrLeadCaptureFiles
			}
			total += file.Size
			selected = append(selected, file)
		}
	}
	return selected, nil
}

func copyLeadMailFile(file *mail_model.Attachment, dest string) error {
	if storage.Attachments == nil {
		return fmt.Errorf("附件存储不可用")
	}
	source, err := storage.Attachments.Open(mail_service.ObjectPath(file.UUID))
	if err != nil {
		return err
	}
	defer source.Close()

	info, err := source.Stat()
	if err != nil {
		return err
	}
	if info.Size() != file.Size {
		return fmt.Errorf("邮件附件大小与记录不一致")
	}
	n, err := storage.Attachments.Save(dest, io.LimitReader(source, file.Size), file.Size)
	if err != nil {
		return err
	}
	if n != file.Size {
		return fmt.Errorf("线索附件保存不完整")
	}
	return nil
}

func cleanLeadMailObjects(paths []string) {
	if storage.Attachments == nil {
		return
	}
	for _, path := range paths {
		if err := storage.Attachments.Delete(path); err != nil {
			log.Warn("Could not clean up a private lead attachment: %v", err)
		}
	}
}

// CaptureMailToLead copies only what the mail owner explicitly confirms. All
// database writes commit together; any copied objects from a failed request
// are removed. The per-lead token and attachment keys make retries idempotent.
func CaptureMailToLead(ctx context.Context, doer *user_model.User, messageID, leadID int64, input LeadMailCaptureInput) error {
	if _, _, err := captureMailTarget(ctx, doer, messageID, leadID); err != nil {
		return err
	}
	token, err := uuid.Parse(input.RequestToken)
	if err != nil || token == uuid.Nil {
		return ErrLeadCaptureToken
	}
	content := strings.TrimSpace(strings.ReplaceAll(input.Content, "\r\n", "\n"))
	if content == "" && len(input.AttachmentIDs) == 0 {
		return ErrLeadCaptureEmpty
	}
	if len(input.AttachmentIDs) > mail_service.MaxAttachmentCount {
		return ErrLeadCaptureFiles
	}
	if content != "" && (!utf8.ValidString(content) || utf8.RuneCountInString(content) > LeadMailCaptureMaxRunes ||
		(input.ContentKind != odm_model.LeadMailNote && input.ContentKind != odm_model.LeadMailExcerpt && input.ContentKind != odm_model.LeadMailAIExtract)) {
		return ErrLeadCaptureText
	}

	var createdPaths []string
	source := &odm_model.LeadMailSource{LeadID: leadID, MessageID: messageID, CreatedBy: doer.ID, RequestToken: token.String()}
	err = db.WithTx(ctx, func(tx context.Context) error {
		// Same lock order as changes to the relationship; no business values
		// or timestamps change. Revalidate after acquiring both locks.
		if _, err := db.GetEngine(tx).Where("id = ? AND user_id = ?", messageID, doer.ID).
			SetExpr("id", "id").NoAutoTime().Update(new(mail_model.Message)); err != nil {
			return err
		}
		if _, err := db.GetEngine(tx).ID(leadID).SetExpr("id", "id").NoAutoTime().Update(new(odm_model.Lead)); err != nil {
			return err
		}
		message, _, err := captureMailTarget(tx, doer, messageID, leadID)
		if err != nil {
			return err
		}
		prior := new(odm_model.LeadMailSource)
		found, err := db.GetEngine(tx).Where("lead_id = ? AND request_token = ?", leadID, token.String()).Get(prior)
		if err != nil {
			return err
		}
		if found {
			if prior.MessageID != messageID || prior.CreatedBy != doer.ID {
				return ErrLeadCaptureToken
			}
			return nil
		}
		if content != "" && input.ContentKind == odm_model.LeadMailExcerpt &&
			!strings.Contains(strings.ReplaceAll(message.TextBody, "\r\n", "\n"), content) {
			return ErrLeadCaptureText
		}
		files, err := captureSelectedFiles(tx, doer, messageID, leadID, input.AttachmentIDs)
		if err != nil {
			return err
		}
		if content == "" && len(files) == 0 {
			return ErrLeadCaptureExists
		}
		if content != "" && input.ContentKind == odm_model.LeadMailAIExtract {
			draft, err := verifyMailDemandDraft(input.AIPreviewToken, doer.ID, messageID, leadID, token.String())
			if err != nil {
				return err
			}
			claimed, err := odm_model.ClaimAIDraft(tx, draft.AuditID, "mail", messageID, doer.ID, mailDemandScenario, "confirmed")
			if err != nil {
				return err
			}
			if !claimed {
				return ErrMailDemandExpired
			}
		}
		if content != "" {
			note, err := insertLeadFollowup(tx, doer.ID, leadID, content)
			if err != nil {
				return err
			}
			source.FollowupID, source.ContentKind = note.ID, input.ContentKind
		}
		if _, err := db.GetEngine(tx).Insert(source); err != nil {
			return err
		}
		for _, file := range files {
			item := &odm_model.LeadAttachment{LeadID: leadID, MailSourceID: source.ID, SourceAttachmentID: file.ID,
				UUID: uuid.NewString(), Name: file.Name, Size: file.Size}
			path := item.RelativePath()
			createdPaths = append(createdPaths, path)
			if err := copyLeadMailFile(file, path); err != nil {
				return err
			}
			if _, err := db.GetEngine(tx).Insert(item); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		cleanLeadMailObjects(createdPaths)
		return err
	}
	if source.ID > 0 {
		audit.RecordAs(ctx, doer, audit_model.UserMailLeadCapture, audit.ScopeFromUserID(ctx, doer.ID), "message_id", messageID, "lead_id", leadID, "capture_id", source.ID)
	}
	return nil
}

// Called inside the lead delete transaction. Remove objects only if its
// database changes are committed; the source mail is never changed.
func deleteLeadMailCaptures(ctx context.Context, leadID int64) ([]string, error) {
	var attachments []*odm_model.LeadAttachment
	if err := db.GetEngine(ctx).Where("lead_id = ?", leadID).Cols("uuid").Find(&attachments); err != nil {
		return nil, err
	}
	if _, err := db.GetEngine(ctx).Where("lead_id = ?", leadID).Delete(new(odm_model.LeadAttachment)); err != nil {
		return nil, err
	}
	if _, err := db.GetEngine(ctx).Where("lead_id = ?", leadID).Delete(new(odm_model.LeadMailSource)); err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(attachments))
	for _, file := range attachments {
		paths = append(paths, file.RelativePath())
	}
	return paths, nil
}
